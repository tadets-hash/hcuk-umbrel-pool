package bitcoin

import (
	"bufio"
	"context"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"sync"
	"time"
)

// ZMTP 3.0 wire constants (RFC 23 / libzmq 4.x compatible, pure Go, zero CGo).
const (
	zmtpFlagMore    byte = 0x01
	zmtpFlagLong    byte = 0x02
	zmtpFlagCommand byte = 0x04

	zmtpMaxFrameSize = 1 << 20 // 1 MiB safety cap
)

// ZMQStatus captures the live connection state of the ZMQ hashblock subscriber.
type ZMQStatus struct {
	Connected bool   `json:"connected"`
	Endpoint  string `json:"endpoint"`
	LastError string `json:"last_error,omitempty"`
}

// ZMQSubscriber connects to Bitcoin Core's zmqpubhashblock TCP endpoint using
// pure-Go ZMTP 3.0 NULL-mechanism SUB framing (no libzmq / CGo dependency).
type ZMQSubscriber struct {
	addr    string
	topic   string
	onBlock func(blockHashHex string, recvAt time.Time)

	mu        sync.RWMutex
	connected bool
	lastErr   string
}

func NewZMQSubscriber(host string, port int, topic string, onBlock func(blockHashHex string, recvAt time.Time)) *ZMQSubscriber {
	if topic == "" {
		topic = "hashblock"
	}
	return &ZMQSubscriber{
		addr:    fmt.Sprintf("%s:%d", host, port),
		topic:   topic,
		onBlock: onBlock,
	}
}

func (z *ZMQSubscriber) Status() ZMQStatus {
	z.mu.RLock()
	defer z.mu.RUnlock()
	return ZMQStatus{
		Connected: z.connected,
		Endpoint:  "tcp://" + z.addr,
		LastError: z.lastErr,
	}
}

func (z *ZMQSubscriber) setState(connected bool, errMsg string) {
	z.mu.Lock()
	z.connected = connected
	z.lastErr = errMsg
	z.mu.Unlock()
}

// Run maintains the ZMQ SUB connection with exponential backoff until ctx is canceled.
func (z *ZMQSubscriber) Run(ctx context.Context) {
	backoff := 1 * time.Second
	const maxBackoff = 30 * time.Second
	loggedDown := false

	for {
		select {
		case <-ctx.Done():
			z.setState(false, "")
			return
		default:
		}

		err := z.runOnce(ctx)
		if ctx.Err() != nil {
			z.setState(false, "")
			return
		}
		if err != nil {
			z.setState(false, err.Error())
			if !loggedDown {
				log.Printf("[zmq] hashblock subscriber disconnected (%s): %v (will retry quietly)", z.addr, err)
				loggedDown = true
			}
		} else {
			backoff = 1 * time.Second
			loggedDown = false
		}

		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			z.setState(false, "")
			return
		case <-timer.C:
		}
		backoff *= 2
		if backoff > maxBackoff {
			backoff = maxBackoff
		}
	}
}

func (z *ZMQSubscriber) runOnce(ctx context.Context) error {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", z.addr)
	if err != nil {
		return err
	}
	defer conn.Close()

	// Ensure context cancellation unblocks any pending read immediately.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = conn.SetDeadline(time.Now())
			_ = conn.Close()
		case <-done:
		}
	}()

	if err := zmtpHandshakeSUB(conn, z.topic); err != nil {
		return fmt.Errorf("zmtp handshake: %w", err)
	}

	z.setState(true, "")
	log.Printf("[zmq] subscribed to %q on tcp://%s", z.topic, z.addr)

	br := bufio.NewReaderSize(conn, 4096)
	for {
		parts, isCmd, err := zmtpReadMultipart(br)
		if err != nil {
			return err
		}
		if isCmd || len(parts) < 2 {
			continue
		}
		if string(parts[0]) == z.topic {
			hashHex := hex.EncodeToString(parts[1])
			if z.onBlock != nil {
				z.onBlock(hashHex, time.Now())
			}
		}
	}
}

// buildZMTPGreeting returns the 64-byte ZMTP 3.0 NULL client greeting.
func buildZMTPGreeting() [64]byte {
	var g [64]byte
	g[0] = 0xff
	g[9] = 0x7f
	g[10] = 0x03 // major version 3
	g[11] = 0x00 // minor version 0
	copy(g[12:32], "NULL")
	g[32] = 0x00 // as-server = false
	return g
}

// zmtpWriteFrame writes a single ZMTP 3.0 command or message frame.
func zmtpWriteFrame(w io.Writer, flags byte, payload []byte) error {
	if len(payload) <= 255 {
		hdr := []byte{flags &^ zmtpFlagLong, byte(len(payload))}
		if _, err := w.Write(hdr); err != nil {
			return err
		}
	} else {
		var hdr [9]byte
		hdr[0] = flags | zmtpFlagLong
		binary.BigEndian.PutUint64(hdr[1:9], uint64(len(payload)))
		if _, err := w.Write(hdr[:]); err != nil {
			return err
		}
	}
	if len(payload) > 0 {
		_, err := w.Write(payload)
		return err
	}
	return nil
}

// zmtpReadFrame reads a single ZMTP 3.0 frame.
func zmtpReadFrame(r io.Reader) (flags byte, payload []byte, err error) {
	var fb [1]byte
	if _, err := io.ReadFull(r, fb[:]); err != nil {
		return 0, nil, err
	}
	flags = fb[0]
	var length uint64
	if flags&zmtpFlagLong != 0 {
		var lb [8]byte
		if _, err := io.ReadFull(r, lb[:]); err != nil {
			return 0, nil, err
		}
		length = binary.BigEndian.Uint64(lb[:])
	} else {
		var lb [1]byte
		if _, err := io.ReadFull(r, lb[:]); err != nil {
			return 0, nil, err
		}
		length = uint64(lb[0])
	}
	if length > zmtpMaxFrameSize {
		return 0, nil, fmt.Errorf("zmtp frame too large: %d", length)
	}
	if length == 0 {
		return flags, nil, nil
	}
	payload = make([]byte, length)
	if _, err := io.ReadFull(r, payload); err != nil {
		return 0, nil, err
	}
	return flags, payload, nil
}

// zmtpReadMultipart reads all frames of a ZMTP multipart message or single command.
func zmtpReadMultipart(r io.Reader) (parts [][]byte, isCmd bool, err error) {
	for {
		flags, payload, err := zmtpReadFrame(r)
		if err != nil {
			return nil, false, err
		}
		if flags&zmtpFlagCommand != 0 {
			return [][]byte{payload}, true, nil
		}
		parts = append(parts, payload)
		if flags&zmtpFlagMore == 0 {
			return parts, false, nil
		}
		if len(parts) > 16 {
			return nil, false, errors.New("zmtp multipart message exceeded 16 frames")
		}
	}
}

// buildZMTPReadySUB builds the READY command payload declaring Socket-Type = SUB.
func buildZMTPReadySUB() []byte {
	const propName = "Socket-Type"
	const propVal = "SUB"
	buf := make([]byte, 0, 1+5+1+len(propName)+4+len(propVal))
	buf = append(buf, 5)
	buf = append(buf, "READY"...)
	buf = append(buf, byte(len(propName)))
	buf = append(buf, propName...)
	var vlen [4]byte
	binary.BigEndian.PutUint32(vlen[:], uint32(len(propVal)))
	buf = append(buf, vlen[:]...)
	buf = append(buf, propVal...)
	return buf
}

// zmtpHandshakeSUB performs the ZMTP 3.0 NULL handshake and subscribes to topic.
func zmtpHandshakeSUB(conn net.Conn, topic string) error {
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	defer func() { _ = conn.SetDeadline(time.Time{}) }()

	greeting := buildZMTPGreeting()
	if _, err := conn.Write(greeting[:]); err != nil {
		return fmt.Errorf("write greeting: %w", err)
	}

	var srvGreeting [64]byte
	if _, err := io.ReadFull(conn, srvGreeting[:]); err != nil {
		return fmt.Errorf("read greeting: %w", err)
	}
	if srvGreeting[0] != 0xff || srvGreeting[9] != 0x7f {
		return fmt.Errorf("invalid zmtp signature: %x..%x", srvGreeting[0], srvGreeting[9])
	}

	// Send READY command (Socket-Type: SUB)
	if err := zmtpWriteFrame(conn, zmtpFlagCommand, buildZMTPReadySUB()); err != nil {
		return fmt.Errorf("write READY: %w", err)
	}

	// Read server READY command
	flags, payload, err := zmtpReadFrame(conn)
	if err != nil {
		return fmt.Errorf("read server READY: %w", err)
	}
	if flags&zmtpFlagCommand == 0 || len(payload) < 6 || string(payload[1:6]) != "READY" {
		return fmt.Errorf("expected READY command from server")
	}

	// Subscribe to topic: ZMTP 3.0 SUB message frame = 0x01 || topic
	sub := make([]byte, 1+len(topic))
	sub[0] = 0x01
	copy(sub[1:], topic)
	if err := zmtpWriteFrame(conn, 0x00, sub); err != nil {
		return fmt.Errorf("write subscription: %w", err)
	}
	return nil
}
