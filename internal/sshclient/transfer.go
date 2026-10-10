package sshclient

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/trzsz/trzsz-go/trzsz"
)

// PrepareTransferTools makes bundled and Homebrew tools visible when macOS
// launches the application without the user's shell PATH.
func PrepareTransferTools() {
	paths := filepath.SplitList(os.Getenv("PATH"))
	if executable, err := os.Executable(); err == nil {
		paths = append([]string{filepath.Dir(executable)}, paths...)
	}
	paths = append(paths, "/opt/homebrew/bin", "/usr/local/bin")
	_ = os.Setenv("PATH", strings.Join(paths, string(os.PathListSeparator)))
}

type transferOutput struct{ io.Writer }

var zmodemInitHeader = regexp.MustCompile(`\*\*\x18B0[01][0-9a-f]{12}`)

func (w transferOutput) Write(data []byte) (int, error) {
	text := data
	if bytes.Contains(data, []byte("**\x18B")) {
		text = zmodemInitHeader.ReplaceAll(data, nil)
	}
	if len(text) == 0 {
		return len(data), nil
	}
	n, err := w.Writer.Write(text)
	if err == nil && n != len(text) {
		err = io.ErrShortWrite
	}
	return len(data), err
}

func (transferOutput) Close() error { return nil }

// All protocol bytes pass through this bridge before reaching the bounded UI
// output queue. File data must never be decoded as text or dropped by that queue.
type transferBridge struct {
	filter       *trzsz.TrzszFilter
	serverInput  io.WriteCloser
	clientInput  *io.PipeWriter
	serverOutput *protocolOutput
	inputReader  *io.PipeReader
	outputReader *io.PipeReader
	closeOnce    sync.Once
}

func newTransferBridge(output io.Writer, serverInput io.WriteCloser, columns int) *transferBridge {
	inputReader, clientInput := io.Pipe()
	outputReader, serverOutput := io.Pipe()
	bridge := &transferBridge{
		serverInput: serverInput,
		clientInput: clientInput, serverOutput: &protocolOutput{writer: serverOutput},
		inputReader: inputReader, outputReader: outputReader,
	}
	bridge.filter = trzsz.NewTrzszFilter(inputReader, transferOutput{output}, serverInput, outputReader,
		trzsz.TrzszOptions{TerminalColumns: int32(columns), EnableZmodem: true})
	return bridge
}

func (b *transferBridge) Close() {
	b.closeOnce.Do(func() {
		_ = b.serverInput.Close()
		b.filter.Close()
		_ = b.clientInput.Close()
		_ = b.serverOutput.Close()
		_ = b.inputReader.Close()
		_ = b.outputReader.Close()
	})
}

// ZMODEM detection needs its initial header in a single read. SSH writes may
// split that header anywhere, so retain only a possible incomplete suffix.
type protocolOutput struct {
	mu         sync.Mutex
	writer     *io.PipeWriter
	pending    []byte
	timer      *time.Timer
	closed     bool
	generation uint64
}

func zmodemHeaderPrefix(data []byte) bool {
	if len(data) >= 18 {
		return false
	}
	for i, value := range data {
		switch i {
		case 0, 1:
			if value != '*' {
				return false
			}
		case 2:
			if value != 0x18 {
				return false
			}
		case 3:
			if value != 'B' {
				return false
			}
		case 4:
			if value != '0' {
				return false
			}
		case 5:
			if value != '0' && value != '1' {
				return false
			}
		default:
			if !(value >= '0' && value <= '9' || value >= 'a' && value <= 'f') {
				return false
			}
		}
	}
	return true
}

func (p *protocolOutput) Write(data []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return 0, io.ErrClosedPipe
	}
	length := len(data)
	p.generation++
	generation := p.generation
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
	if len(p.pending) != 0 {
		data = append(p.pending, data...)
		p.pending = nil
	}
	suffix := 0
	for size := 1; size < 18 && size <= len(data); size++ {
		if zmodemHeaderPrefix(data[len(data)-size:]) {
			suffix = size
		}
	}
	if suffix > 0 {
		p.pending = append([]byte(nil), data[len(data)-suffix:]...)
		data = data[:len(data)-suffix]
	}
	for len(data) > 0 {
		match := zmodemInitHeader.FindIndex(data)
		if match == nil {
			break
		}
		if match[0] > 0 {
			if _, err := p.writer.Write(data[:match[0]]); err != nil {
				return 0, err
			}
		}
		if _, err := p.writer.Write(data[match[0]:match[1]]); err != nil {
			return 0, err
		}
		data = data[match[1]:]
	}
	if len(data) > 0 {
		if _, err := p.writer.Write(data); err != nil {
			return 0, err
		}
	}
	if len(p.pending) > 0 {
		p.timer = time.AfterFunc(50*time.Millisecond, func() {
			p.mu.Lock()
			defer p.mu.Unlock()
			if !p.closed && generation == p.generation && len(p.pending) > 0 {
				_, _ = p.writer.Write(p.pending)
				p.pending = nil
			}
		})
	}
	return length, nil
}

func (p *protocolOutput) Close() error {
	// Unblock an in-flight write before taking its lock.
	err := p.writer.Close()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	if p.timer != nil {
		p.timer.Stop()
	}
	p.pending = nil
	return err
}
