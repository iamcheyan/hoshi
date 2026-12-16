package tabs

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"time"

	"github.com/muesli/cancelreader"
	"golang.org/x/term"
)

const (
	frameAttach byte = iota + 1
	frameReady
	frameInput
	frameResize
	framePaint
	frameEnd
)

const (
	frontendTimeout = time.Second
	maxFrameInput   = 4096
	maxFramePaint   = 8 << 20
	maxSharedPaste  = 8 << 20
)

func readFrame(r io.Reader, limit int) (byte, []byte, error) {
	var header [5]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return 0, nil, err
	}
	size := binary.BigEndian.Uint32(header[1:])
	if size > uint32(limit) {
		return 0, nil, errors.New("tabs: oversized frontend message")
	}
	data := make([]byte, size)
	_, err := io.ReadFull(r, data)
	return header[0], data, err
}

func writeFrame(conn net.Conn, kind byte, data []byte) error {
	if err := conn.SetWriteDeadline(time.Now().Add(frontendTimeout)); err != nil {
		return err
	}
	var header [5]byte
	header[0] = kind
	binary.BigEndian.PutUint32(header[1:], uint32(len(data)))
	buffers := net.Buffers{header[:], data}
	_, err := buffers.WriteTo(conn)
	return err
}

type frontendSize struct{ width, height int }

func terminalSize(out *os.File) (frontendSize, error) {
	w, h, err := term.GetSize(int(out.Fd()))
	return frontendSize{min(512, max(1, w)), min(256, max(1, h))}, err
}

func (s frontendSize) encode() []byte {
	var b [4]byte
	binary.BigEndian.PutUint16(b[:2], uint16(s.width))
	binary.BigEndian.PutUint16(b[2:], uint16(s.height))
	return b[:]
}

func decodeSize(data []byte) (frontendSize, bool) {
	if len(data) != 4 {
		return frontendSize{}, false
	}
	w, h := int(binary.BigEndian.Uint16(data)), int(binary.BigEndian.Uint16(data[2:]))
	return frontendSize{w, h}, w >= 1 && w <= 512 && h >= 1 && h <= 256
}

// Attach opens a frontend connection without taking over the terminal until the
// workspace owner has accepted it. The caller closes the returned connection.
func Attach(ctx context.Context, addr, token string, out *os.File) (net.Conn, error) {
	size, err := terminalSize(out)
	if err != nil {
		return nil, err
	}
	dialer := net.Dialer{Timeout: frontendTimeout}
	conn, err := dialer.DialContext(ctx, "tcp4", addr)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	if err := writeFrame(conn, frameAttach, append(size.encode(), token...)); err == nil {
		_ = conn.SetReadDeadline(time.Now().Add(frontendTimeout))
		kind, data, readErr := readFrame(conn, 0)
		if readErr == nil && kind == frameReady && len(data) == 0 {
			_ = conn.SetReadDeadline(time.Time{})
			return conn, nil
		}
	}
	_ = conn.Close()
	return nil, errors.New("tabs: workspace owner did not accept the connection")
}

type terminalInput struct {
	data []byte
	err  error
}

func readTerminalInput(in *os.File) (<-chan terminalInput, func(), error) {
	reader, err := cancelreader.NewReader(in)
	if err != nil {
		return nil, nil, err
	}
	input := make(chan terminalInput, 8)
	done := make(chan struct{})
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		for {
			buf := make([]byte, maxFrameInput)
			n, err := reader.Read(buf)
			select {
			case input <- terminalInput{buf[:n], err}:
			case <-done:
				return
			}
			if err != nil {
				return
			}
		}
	}()
	return input, func() {
		close(done)
		if reader.Cancel() {
			<-readDone
		}
		_ = reader.Close()
	}, nil
}

// RunFrontend forwards input and size from a real terminal and paints the
// frames composed by the workspace owner.
func RunFrontend(ctx context.Context, conn net.Conn, in, out *os.File) (err error) {
	restore, err := enterTerminal(in, out)
	if err != nil {
		return err
	}
	defer restore(&err)
	inputs, stop, err := readTerminalInput(in)
	if err != nil {
		return err
	}
	defer stop()
	done := make(chan struct{})
	defer close(done)
	type response struct {
		kind byte
		data []byte
		err  error
	}
	frames := make(chan response)
	go func() {
		for {
			kind, data, err := readFrame(conn, maxFramePaint)
			select {
			case frames <- response{kind, data, err}:
			case <-done:
				return
			}
			if err != nil || kind == frameEnd {
				return
			}
		}
	}()
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()
	var lastSize frontendSize
	sendSize := func() error {
		size, err := terminalSize(out)
		if err != nil || size == lastSize {
			return err
		}
		lastSize = size
		return writeFrame(conn, frameResize, size.encode())
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case input := <-inputs:
			if len(input.data) > 0 {
				if err := sendSize(); err != nil {
					return err
				}
				if err := writeFrame(conn, frameInput, input.data); err != nil {
					return err
				}
			}
			if input.err != nil {
				if errors.Is(input.err, io.EOF) {
					return nil
				}
				return input.err
			}
		case <-ticker.C:
			if err := sendSize(); err != nil {
				return err
			}
		case frame := <-frames:
			if frame.err != nil {
				return fmt.Errorf("tabs: workspace connection lost: %w", frame.err)
			}
			switch frame.kind {
			case frameEnd:
				if len(frame.data) > 0 {
					return errors.New(string(frame.data))
				}
				return nil
			case framePaint:
				if _, err := out.Write(frame.data); err != nil {
					return err
				}
			default:
				return errors.New("tabs: invalid workspace response")
			}
		}
	}
}
