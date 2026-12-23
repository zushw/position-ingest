// Package brokertest puts something between a test and a real service, to take the service away and bring it back.
package brokertest

import (
	"io"
	"net"
	"net/url"
	"sync"
	"testing"
)

// Proxy forwards to a service.
type Proxy struct {
	URL string // the address of the service, through the proxy

	t        *testing.T
	service  string
	address  string
	mu       sync.Mutex
	listener net.Listener
	open     []net.Conn
	frozen   chan struct{}
}

// NewProxy starts one in front of the service at rawURL.
func NewProxy(t *testing.T, rawURL string) *Proxy {
	t.Helper()
	target, err := url.Parse(rawURL)
	if err != nil {
		t.Fatal(err)
	}
	p := &Proxy{t: t, service: target.Host, address: "127.0.0.1:0", frozen: make(chan struct{})}
	p.Restore()
	p.address = p.listener.Addr().String()
	target.Host = p.address
	p.URL = target.String()
	t.Cleanup(p.Cut)
	return p
}

// Cut closes every connection and refuses new ones, as a service that ended.
func (p *Proxy) Cut() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.listener != nil {
		_ = p.listener.Close()
		p.listener = nil
	}
	for _, conn := range p.open {
		_ = conn.Close()
	}
	p.open = nil
}

// Freeze stops reading from the clients for good, as a service that hangs with its connections open.
func (p *Proxy) Freeze() { close(p.frozen) }

// Restore listens again, on the same address.
func (p *Proxy) Restore() {
	p.t.Helper()
	listener, err := net.Listen("tcp", p.address)
	if err != nil {
		p.t.Fatal(err)
	}
	p.mu.Lock()
	p.listener = listener
	p.mu.Unlock()
	go func() {
		for {
			client, err := listener.Accept()
			if err != nil {
				return
			}
			go p.forward(client)
		}
	}()
}

func (p *Proxy) forward(client net.Conn) {
	server, err := net.Dial("tcp", p.service)
	if err != nil {
		_ = client.Close()
		return
	}
	p.mu.Lock()
	p.open = append(p.open, client, server)
	p.mu.Unlock()
	go func() {
		_, _ = io.Copy(client, server)
		_ = client.Close()
	}()
	buf := make([]byte, 4096)
	for {
		n, err := client.Read(buf)
		if err != nil {
			_ = server.Close()
			return
		}
		select {
		case <-p.frozen:
			return
		default:
		}
		if _, err := server.Write(buf[:n]); err != nil {
			return
		}
	}
}
