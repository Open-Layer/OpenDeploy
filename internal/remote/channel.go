package remote

import (
	"context"
	"io"
	"net"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	// maxPending is how many things the server can leave without an answer. The
	// library keeps what each one received, up to 2 MB, until the server closes
	// it too.
	maxPending = 32
	// pendingTime is how long the server has to answer. OpenSSH does it at once.
	pendingTime = 30 * time.Second
)

// channel is one thing inside of a connection: a command, or a connection to
// the socket of Docker.
type channel struct {
	ssh.Channel
	conn *Conn
	// ended closes when the server closed it, or the connection ended. code is
	// how a command ended then, or less than zero when nobody said it.
	ended chan struct{}
	code  int
	once  sync.Once
}

// open opens something inside of the connection.
func (c *Conn) open(ctx context.Context, kind string, payload []byte) (*channel, error) {
	type result struct {
		channel *channel
		err     error
	}
	opened := make(chan result, 1)
	go func() {
		raw, requests, err := c.client.OpenChannel(kind, payload)
		if err != nil {
			opened <- result{err: err}
			return
		}
		out := &channel{Channel: raw, conn: c, ended: make(chan struct{}), code: -1}
		go out.listen(requests)
		go func() { _, _ = io.Copy(io.Discard, raw.Stderr()) }()
		opened <- result{channel: out}
	}()
	select {
	case r := <-opened:
		return r.channel, r.err
	case <-ctx.Done():
	}
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		if r := <-opened; r.channel != nil {
			_ = r.channel.Channel.Close()
			<-r.channel.ended
		}
	}()
	c.expect(answered)
	return nil, ctx.Err()
}

// listen reads what the server says about a channel until it closes it.
func (ch *channel) listen(requests <-chan *ssh.Request) {
	for request := range requests {
		var status struct{ Code uint32 }
		if request.Type == "exit-status" && ssh.Unmarshal(request.Payload, &status) == nil {
			ch.code = int(status.Code)
		}
		if request.WantReply {
			_ = request.Reply(false, nil)
		}
	}
	close(ch.ended)
}

// Start runs a command. It returns when the server says that it does it.
func (ch *channel) Start(text string) error {
	accepted, err := ch.SendRequest("exec", true, ssh.Marshal(struct{ Command string }{text}))
	if err != nil || !accepted {
		return errRefusedCommand
	}
	return nil
}

// Close ends it. What waits for the server inside of it ends when the server
// closes it too, or with the connection.
func (ch *channel) Close() error {
	var err error
	ch.once.Do(func() {
		err = ch.Channel.Close()
		ch.conn.expect(ch.ended)
	})
	return err
}

// expect ends the connection when the server does not answer in time, or leaves
// too much without an answer. A server that does it on purpose would fill the
// memory of the panel.
func (c *Conn) expect(answered <-chan struct{}) {
	select {
	case <-answered:
		return
	default:
	}
	if c.pending.Add(1) > maxPending {
		_ = c.Close()
	}
	go func() {
		defer c.pending.Add(-1)
		timer := time.NewTimer(pendingTime)
		defer timer.Stop()
		select {
		case <-answered:
		case <-c.down:
		case <-timer.C:
			_ = c.Close()
		}
	}()
}

// The library has no addresses and no limits of time for what is inside of a
// connection. The question in Link.watch is what ends the ones that wait.
func (*channel) LocalAddr() net.Addr              { return &net.UnixAddr{Net: "unix"} }
func (*channel) RemoteAddr() net.Addr             { return &net.UnixAddr{Net: "unix", Name: Socket} }
func (*channel) SetDeadline(time.Time) error      { return nil }
func (*channel) SetReadDeadline(time.Time) error  { return nil }
func (*channel) SetWriteDeadline(time.Time) error { return nil }
