package localterminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/creack/pty"
)

type Client struct {
	command *exec.Cmd
	pty     *os.File
	shell   string
	mu      sync.Mutex
	closed  bool
}

func Start(output io.Writer, rows, columns int) (*Client, error) {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	if !filepath.IsAbs(shell) {
		resolved, err := exec.LookPath(shell)
		if err != nil {
			return nil, fmt.Errorf("查找本机 Shell 失败: %w", err)
		}
		shell = resolved
	}
	if rows <= 0 {
		rows = 30
	}
	if columns <= 0 {
		columns = 100
	}
	args, promptEnvironment := shellConfiguration(filepath.Base(shell))
	command := exec.Command(shell, args...)
	command.Env = append(os.Environ(), append([]string{"TERM=xterm-256color", "CLICOLOR=1"}, promptEnvironment...)...)
	if home, err := os.UserHomeDir(); err == nil {
		command.Dir = home
	}
	terminal, err := pty.StartWithSize(command, &pty.Winsize{Rows: uint16(rows), Cols: uint16(columns)})
	if err != nil {
		return nil, fmt.Errorf("启动本机 Shell 失败: %w", err)
	}
	client := &Client{command: command, pty: terminal, shell: shell}
	go func() { _, _ = io.Copy(output, terminal) }()
	return client, nil
}

// shellConfiguration starts an interactive shell without user prompt themes.
// Themes such as Powerlevel10k rely on terminal glyphs and cursor controls that
// the MVP text grid does not emulate yet.
func shellConfiguration(shellName string) ([]string, []string) {
	switch shellName {
	case "zsh":
		return []string{"-f", "-i"}, []string{"PS1=[%n@%m ~]%# ", "PROMPT_EOL_MARK="}
	case "bash":
		return []string{"--noprofile", "--norc", "-i"}, []string{`PS1=[\u@\h \W]\$ `}
	default:
		return []string{"-i"}, []string{"PS1=[user@localhost ~]$ "}
	}
}

func (c *Client) Name() string { return filepath.Base(c.shell) }

func (c *Client) Write(data []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("本机终端已退出")
	}
	_, err := c.pty.Write(data)
	return err
}

func (c *Client) Resize(rows, columns int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("本机终端已退出")
	}
	return pty.Setsize(c.pty, &pty.Winsize{Rows: uint16(rows), Cols: uint16(columns)})
}

func (c *Client) Wait() error { return c.command.Wait() }

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	err := c.pty.Close()
	if c.command.Process != nil {
		_ = c.command.Process.Kill()
	}
	return err
}
