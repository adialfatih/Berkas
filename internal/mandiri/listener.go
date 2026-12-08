package mandiri

import (
	"bufio"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"sync"
	"time"
)

// Split serves TLS and plain HTTP on one port: a TLS handshake begins with
// byte 0x16, anything else is plain HTTP and is sent to the HTTPS address.
type Split struct {
	inner      net.Listener
	tlsConns   chan net.Conn
	plainConns chan net.Conn
	done       chan struct{}
	once       sync.Once
}

func NewSplit(inner net.Listener) *Split {
	s := &Split{inner: inner, tlsConns: make(chan net.Conn), plainConns: make(chan net.Conn), done: make(chan struct{})}
	go s.accept()
	return s
}

func (s *Split) accept() {
	defer s.Close()
	for {
		conn, err := s.inner.Accept()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				time.Sleep(50 * time.Millisecond)
				continue
			}
			return
		}
		go s.sort(conn)
	}
}

func (s *Split) sort(conn net.Conn) {
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(conn)
	first, err := r.Peek(1)
	conn.SetReadDeadline(time.Time{})
	if err != nil {
		conn.Close()
		return
	}
	target := s.plainConns
	if first[0] == 0x16 {
		target = s.tlsConns
	}
	select {
	case target <- &peekedConn{conn, r}:
	case <-s.done:
		conn.Close()
	}
}

func (s *Split) Close() error {
	s.once.Do(func() { close(s.done) })
	return s.inner.Close()
}

// TLS returns the listener of HTTPS connections.
func (s *Split) TLS(config *tls.Config) net.Listener {
	return tls.NewListener(&chanListener{s, s.tlsConns}, config)
}

// Plain returns the listener of plain HTTP connections.
func (s *Split) Plain() net.Listener { return &chanListener{s, s.plainConns} }

type chanListener struct {
	split *Split
	conns chan net.Conn
}

func (l *chanListener) Accept() (net.Conn, error) {
	select {
	case c := <-l.conns:
		return c, nil
	case <-l.split.done:
		return nil, net.ErrClosed
	}
}
func (l *chanListener) Close() error   { return l.split.Close() }
func (l *chanListener) Addr() net.Addr { return l.split.inner.Addr() }

type peekedConn struct {
	net.Conn
	r *bufio.Reader
}

func (c *peekedConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// RedirectHTTPS sends plain HTTP requests to the same address over HTTPS.
func RedirectHTTPS(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Connection", "close")
	http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusMovedPermanently)
}
