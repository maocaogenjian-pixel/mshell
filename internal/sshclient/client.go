package sshclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strconv"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"
)

type Options struct {
	Host               string
	Port               int
	Username           string
	Password           string
	PrivateKeyPath     string
	PrivateKeyPassword string
	HostKeyFingerprint string
	Rows               int
	Columns            int
	Timeout            time.Duration
}

type UnknownHostKeyError struct {
	Address     string
	Fingerprint string
}

func (e *UnknownHostKeyError) Error() string {
	return fmt.Sprintf("unknown host key for %s (%s)", e.Address, e.Fingerprint)
}

type HostKeyMismatchError struct {
	Address string
	Want    string
	Got     string
}

func (e *HostKeyMismatchError) Error() string {
	return fmt.Sprintf("host key changed for %s: expected %s, received %s", e.Address, e.Want, e.Got)
}

type Client struct {
	conn     *ssh.Client
	session  *ssh.Session
	stdin    io.WriteCloser
	mu       sync.Mutex
	closed   bool
	transfer *transferBridge
}

func Connect(ctx context.Context, options Options, output io.Writer) (*Client, error) {
	if options.Timeout <= 0 {
		options.Timeout = 12 * time.Second
	}
	if options.Rows <= 0 {
		options.Rows = 30
	}
	if options.Columns <= 0 {
		options.Columns = 100
	}
	auth, err := authMethods(options)
	if err != nil {
		return nil, err
	}
	address := net.JoinHostPort(options.Host, strconv.Itoa(options.Port))
	sshConfig := &ssh.ClientConfig{
		User:            options.Username,
		Auth:            auth,
		HostKeyCallback: verifyHostKey(address, options.HostKeyFingerprint),
		Timeout:         options.Timeout,
	}
	dialer := net.Dialer{Timeout: options.Timeout, KeepAlive: 30 * time.Second}
	netConn, err := dialer.DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, fmt.Errorf("连接 %s 失败: %w", address, err)
	}
	conn, channels, requests, err := ssh.NewClientConn(netConn, address, sshConfig)
	if err != nil {
		netConn.Close()
		return nil, fmt.Errorf("SSH 握手失败: %w", err)
	}
	sshConn := ssh.NewClient(conn, channels, requests)
	session, err := sshConn.NewSession()
	if err != nil {
		sshConn.Close()
		return nil, fmt.Errorf("创建 SSH 会话失败: %w", err)
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		session.Close()
		sshConn.Close()
		return nil, fmt.Errorf("创建标准输入失败: %w", err)
	}
	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := session.RequestPty("xterm-256color", options.Rows, options.Columns, modes); err != nil {
		session.Close()
		sshConn.Close()
		return nil, fmt.Errorf("申请远程终端失败: %w", err)
	}
	bridge := newTransferBridge(output, stdin, options.Columns)
	session.Stdout = bridge.serverOutput
	session.Stderr = bridge.serverOutput
	if err := session.Shell(); err != nil {
		bridge.Close()
		session.Close()
		sshConn.Close()
		return nil, fmt.Errorf("启动远程 Shell 失败: %w", err)
	}
	return &Client{conn: sshConn, session: session, stdin: bridge.clientInput, transfer: bridge}, nil
}

func authMethods(options Options) ([]ssh.AuthMethod, error) {
	if options.PrivateKeyPath == "" {
		if options.Password == "" {
			return nil, errors.New("密码不能为空")
		}
		return []ssh.AuthMethod{ssh.Password(options.Password)}, nil
	}
	key, err := os.ReadFile(options.PrivateKeyPath)
	if err != nil {
		return nil, fmt.Errorf("读取私钥失败: %w", err)
	}
	var signer ssh.Signer
	if options.PrivateKeyPassword != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase(key, []byte(options.PrivateKeyPassword))
	} else {
		signer, err = ssh.ParsePrivateKey(key)
	}
	if err != nil {
		return nil, fmt.Errorf("解析私钥失败（加密私钥请填写私钥密码）: %w", err)
	}
	return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
}

func verifyHostKey(address, expected string) ssh.HostKeyCallback {
	return func(_ string, _ net.Addr, key ssh.PublicKey) error {
		fingerprint := ssh.FingerprintSHA256(key)
		if expected == "" {
			return &UnknownHostKeyError{Address: address, Fingerprint: fingerprint}
		}
		if fingerprint != expected {
			return &HostKeyMismatchError{Address: address, Want: expected, Got: fingerprint}
		}
		return nil
	}
}

func (c *Client) Write(data []byte) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("SSH 会话已断开")
	}
	stdin := c.stdin
	c.mu.Unlock()
	_, err := stdin.Write(data)
	return err
}

func (c *Client) Resize(rows, columns int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("SSH 会话已断开")
	}
	return c.session.WindowChange(rows, columns)
}

func (c *Client) Wait() error {
	err := c.session.Wait()
	if c.transfer != nil {
		c.transfer.Close()
	}
	return err
}

func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	if c.transfer != nil {
		c.transfer.Close()
	}
	_ = c.stdin.Close()
	_ = c.session.Close()
	return c.conn.Close()
}
