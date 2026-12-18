package mysqltest

import (
	"encoding/binary"
	"io"
	"net"
	"sync"
	"sync/atomic"
)

// NoPrepare is a MySQL protocol relay in front of a server that refuses
// server-side prepared statements (COM_STMT_PREPARE), as the PAM MySQL proxy
// does not relay them: everything else goes through unchanged. Plain TCP
// only (it reads the client's packets).
type NoPrepare struct {
	ln      net.Listener
	target  string
	refused atomic.Int64
	wg      sync.WaitGroup
}

const comStmtPrepare = 0x16

// StartNoPrepare relays a local port to the server at target.
func StartNoPrepare(target string) (*NoPrepare, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	p := &NoPrepare{ln: ln, target: target}
	p.wg.Add(1)
	go p.serve()
	return p, nil
}

// Addr is the address the clients connect to.
func (p *NoPrepare) Addr() string { return p.ln.Addr().String() }

// Refused counts the COM_STMT_PREPARE commands refused so far.
func (p *NoPrepare) Refused() int64 { return p.refused.Load() }

// Close stops listening (relayed connections end with their peers).
func (p *NoPrepare) Close() {
	_ = p.ln.Close()
	p.wg.Wait()
}

func (p *NoPrepare) serve() {
	defer p.wg.Done()
	for {
		c, err := p.ln.Accept()
		if err != nil {
			return
		}
		go p.relay(c)
	}
}

// lockedWriter serializes the writes of the server's answers and of the
// refusals to the client.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(b)
}

func (p *NoPrepare) relay(client net.Conn) {
	defer client.Close()
	server, err := net.Dial("tcp", p.target)
	if err != nil {
		return
	}
	defer server.Close()
	toClient := &lockedWriter{w: client}
	go func() {
		_, _ = io.Copy(toClient, server)
		_ = client.Close()
	}()
	header := make([]byte, 4)
	for {
		if _, err := io.ReadFull(client, header); err != nil {
			return
		}
		size := int(header[0]) | int(header[1])<<8 | int(header[2])<<16
		payload := make([]byte, size)
		if _, err := io.ReadFull(client, payload); err != nil {
			return
		}
		// A command starts a new exchange (sequence 0).
		if header[3] == 0 && size > 0 && payload[0] == comStmtPrepare {
			p.refused.Add(1)
			_, _ = toClient.Write(errPacket(1, 1295, "HY000", "prepared statements are not relayed"))
			continue
		}
		if _, err := server.Write(append(header, payload...)); err != nil {
			return
		}
	}
}

// errPacket is a MySQL ERR packet.
func errPacket(seq byte, code uint16, state, msg string) []byte {
	body := []byte{0xff, 0, 0, '#'}
	binary.LittleEndian.PutUint16(body[1:3], code)
	body = append(append(body, state...), msg...)
	return append([]byte{byte(len(body)), byte(len(body) >> 8), byte(len(body) >> 16), seq}, body...)
}
