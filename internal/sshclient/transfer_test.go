package sshclient

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

type synchronizedOutput struct {
	sync.Mutex
	bytes.Buffer
}

func (b *synchronizedOutput) Write(data []byte) (int, error) {
	b.Lock()
	defer b.Unlock()
	return b.Buffer.Write(data)
}

func TestZmodemTransfersBinaryFiles(t *testing.T) {
	PrepareTransferTools()
	for _, tool := range []string{"sz", "rz"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("install lrzsz to run the ZMODEM integration test")
		}
	}
	for _, upload := range []bool{false, true} {
		name := "download"
		if upload {
			name = "upload"
		}
		t.Run(name, func(t *testing.T) {
			sourceDir, destinationDir := t.TempDir(), t.TempDir()
			filename := "-传输 test.bin"
			payload := bytes.Repeat([]byte{0, 1, 10, 13, 17, 19, 24, 255}, 8192)
			source := filepath.Join(sourceDir, filename)
			if err := os.WriteFile(source, payload, 0600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "sz", "-e", "-b", "--", source)
			if upload {
				cmd = exec.CommandContext(ctx, "rz", "-e", "-b", "-E")
				cmd.Dir = destinationDir
			}
			stdin, err := cmd.StdinPipe()
			if err != nil {
				t.Fatal(err)
			}
			output := &synchronizedOutput{}
			bridge := newTransferBridge(output, stdin, 100)
			defer bridge.Close()
			if upload {
				if _, err := bridge.filter.OneTimeUpload([]string{source}); err != nil {
					t.Fatal(err)
				}
			} else {
				bridge.filter.SetDefaultDownloadPath(destinationDir)
			}
			cmd.Stdout = bridge.serverOutput
			cmd.Stderr = io.Discard
			if err := cmd.Run(); err != nil {
				output.Lock()
				defer output.Unlock()
				t.Fatalf("remote tool failed: %v; output=%q", err, output.Buffer.String())
			}
			// The sender may exit just before the receiving process flushes its file.
			deadline := time.Now().Add(2 * time.Second)
			for {
				received, err := os.ReadFile(filepath.Join(destinationDir, filename))
				if err == nil && bytes.Equal(received, payload) {
					break
				}
				if time.Now().After(deadline) {
					t.Fatalf("received file differs: bytes=%d, err=%v", len(received), err)
				}
				time.Sleep(10 * time.Millisecond)
			}
		})
	}
}

func TestTransferBridgePassesTerminalInputAndCloses(t *testing.T) {
	reader, writer := io.Pipe()
	output := &synchronizedOutput{}
	bridge := newTransferBridge(output, writer, 80)
	defer reader.Close()
	defer bridge.Close()
	input := []byte("echo hello\r")
	done := make(chan error, 1)
	go func() {
		_, err := bridge.clientInput.Write(input)
		done <- err
	}()
	received := make([]byte, len(input))
	if _, err := io.ReadFull(reader, received); err != nil || !bytes.Equal(received, input) {
		t.Fatalf("terminal input=%q err=%v", received, err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	bridge.Close()
	bridge.Close()
	if _, err := bridge.clientInput.Write([]byte("closed")); err == nil {
		t.Fatal("closed transfer bridge accepted input")
	}
}

func TestFragmentedZmodemHeaderIsDeliveredTogether(t *testing.T) {
	reader, writer := io.Pipe()
	stream := &protocolOutput{writer: writer}
	defer stream.Close()
	defer reader.Close()
	header := []byte("**\x18B00000000000000")
	received := make(chan []byte, 1)
	go func() {
		buffer := make([]byte, 100)
		n, _ := reader.Read(buffer)
		received <- buffer[:n]
	}()
	for _, value := range header {
		if _, err := stream.Write([]byte{value}); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case got := <-received:
		if !bytes.Equal(got, header) {
			t.Fatalf("fragmented header=%q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("header was not delivered")
	}
}

func TestTerminalEndingInStarIsNotHeldIndefinitely(t *testing.T) {
	reader, writer := io.Pipe()
	stream := &protocolOutput{writer: writer}
	defer stream.Close()
	defer reader.Close()
	received := make(chan []byte, 1)
	go func() {
		buffer := make([]byte, 10)
		n, _ := reader.Read(buffer)
		received <- buffer[:n]
	}()
	if _, err := stream.Write([]byte("*")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-received:
		if string(got) != "*" {
			t.Fatalf("text=%q", got)
		}
	case <-time.After(time.Second):
		t.Fatal("ordinary text was held indefinitely")
	}
}

func TestZmodemCancelBeforeFileSelection(t *testing.T) {
	// The remote tool must exit through protocol cancellation, before any native
	// file chooser appears or local process is launched.
	PrepareTransferTools()
	if _, err := exec.LookPath("sz"); err != nil {
		t.Skip("install lrzsz for integration tests")
	}
	source := filepath.Join(t.TempDir(), "cancel.bin")
	if err := os.WriteFile(source, []byte("cancel this transfer"), 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sz", "-e", "-b", "--", source)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output := &synchronizedOutput{}
	bridge := newTransferBridge(output, stdin, 80)
	defer bridge.Close()
	bridge.filter.SetDefaultDownloadPath(t.TempDir())
	started := make(chan struct{}, 1)
	bridge.filter.SetTransferStateCallback(func(active bool) {
		if active {
			started <- struct{}{}
		}
	})
	cmd.Stdout = bridge.serverOutput
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("transfer did not start")
	}
	if _, err := bridge.clientInput.Write([]byte{3}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled sender reported success")
		}
		if ctx.Err() != nil {
			t.Fatal("cancel failed to stop the sender before timeout")
		}
	case <-ctx.Done():
		t.Fatal("cancellation did not stop sender")
	}
}
