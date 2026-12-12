package main

import (
	"context"
	"errors"
	cliamp "github.com/cliamp/provider-telegram/sdk"
	"github.com/gotd/td/session"
	"github.com/gotd/td/telegram/downloader"

	"io"
	"net"
	"os"
	"runtime"
	"strconv"
	"sync"
	"time"
)

// Each instance owns its MTProto client. The only transport allowed by the
// host is a connection to a Telegram data center.
type accountStore struct{}

func (accountStore) LoadSession(context.Context) ([]byte, error) {
	var b []byte
	err := cliamp.Call("credentials.get", map[string]string{"key": "account"}, &b)
	if err == nil && len(b) == 0 {
		err = session.ErrNotFound
	}
	return b, err
}
func (accountStore) StoreSession(ctx context.Context, b []byte) error {
	return cliamp.Call("credentials.set", map[string]any{"key": "account", "value": b}, nil)
}

type connection struct {
	id          int
	remote      *net.TCPAddr
	mu          sync.Mutex
	closed      bool
	read, write time.Time
}

func dialDC(ctx context.Context, network, address string) (net.Conn, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	addr, err := net.ResolveTCPAddr(network, address)
	if err != nil {
		return nil, err
	}
	var id int
	if err := cliamp.Call("telegram.connect", map[string]string{"address": address}, &id); err != nil {
		return nil, err
	}
	return &connection{id: id, remote: addr}, nil
}
func (c *connection) LocalAddr() net.Addr  { return &net.TCPAddr{} }
func (c *connection) RemoteAddr() net.Addr { return c.remote }
func (c *connection) SetDeadline(d time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read = d
	c.write = d
	return nil
}
func (c *connection) SetReadDeadline(d time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.read = d
	return nil
}
func (c *connection) SetWriteDeadline(d time.Time) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.write = d
	return nil
}
func (c *connection) check(write bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return net.ErrClosed
	}
	deadline := c.read
	if write {
		deadline = c.write
	}
	if !deadline.IsZero() && time.Now().After(deadline) {
		return os.ErrDeadlineExceeded
	}
	return nil
}
func (c *connection) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	for {
		if err := c.check(false); err != nil {
			return 0, err
		}
		var data []byte
		if err := cliamp.Call("telegram.read", map[string]int{"id": c.id, "limit": min(len(dst), 65536)}, &data); err != nil {
			return 0, err
		}
		if len(data) > 0 {
			return copy(dst, data), nil
		}
		runtime.Gosched()
	}
}
func (c *connection) Write(b []byte) (int, error) {
	if err := c.check(true); err != nil {
		return 0, err
	}
	var n int
	err := cliamp.Call("telegram.write", map[string]any{"id": c.id, "data": b}, &n)
	return n, err
}
func (c *connection) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return cliamp.Call("telegram.close", map[string]int{"id": c.id}, nil)
}

type download struct {
	reader *io.PipeReader
	cancel context.CancelFunc
	offset int
}

var streams = map[string]*download{}
var nextID int

func (p *Provider) openAudio(id string) (any, error) {
	if len(streams) >= 4 {
		return nil, errors.New("too many active streams")
	}
	p.ensureStarted()
	if err := p.wait(); err != nil {
		return nil, err
	}
	chat, message, err := parseURI(uriPrefix + id)
	if err != nil {
		return nil, err
	}
	doc, err := p.fetchDocument(p.baseContext(), chat, message)
	if err != nil {
		return nil, err
	}
	if doc.Size <= 0 || doc.Size > 16<<30 {
		return nil, errors.New("file size outside supported range")
	}
	ctx, cancel := context.WithCancel(p.baseContext())
	reader, writer := io.Pipe()
	nextID++
	token := strconv.Itoa(nextID)
	streams[token] = &download{reader: reader, cancel: cancel}
	go func() {
		_, err := downloader.NewDownloader().Download(p.api, doc.AsInputDocumentFileLocation("")).Stream(ctx, writer)
		writer.CloseWithError(err)
	}()
	return map[string]any{"stream": token, "size": doc.Size}, nil
}
func (p *Provider) readAudio(id string, offset, limit int) (any, error) {
	s := streams[id]
	if s == nil || s.offset != offset || limit <= 0 || limit > 256<<10 {
		return nil, errors.New("invalid stream read")
	}
	b := make([]byte, limit)
	n, err := s.reader.Read(b)
	s.offset += n
	return b[:n], err
}
func closeStream(id string) {
	if s := streams[id]; s != nil {
		s.cancel()
		s.reader.Close()
		delete(streams, id)
	}
}
