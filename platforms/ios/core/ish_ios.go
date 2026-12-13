//go:build ios && appshell && ish

package main

/*
#include "orb_ish.h"
#include <stdlib.h>
*/
import "C"

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/OrdalieTech/orb/agent/tools"
)

const (
	ishOpExec     = 1
	ishOpPTY      = 2
	ishOpWrite    = 3
	ishOpResize   = 4
	ishOpKill     = 5
	ishOpShutdown = 6

	ishOpReady = 0x80
	ishOpData  = 0x81
	ishOpExit  = 0x82
	ishOpErr   = 0x83
)

type ishSession struct {
	onData    func([]byte)
	ptyMu     sync.Mutex
	ptyCh     chan []byte
	ptyW      *io.PipeWriter
	ptyClosed bool
	done      chan ishExit
}

func (s *ishSession) sendPTY(data []byte) {
	s.ptyMu.Lock()
	defer s.ptyMu.Unlock()
	if s.ptyCh == nil || s.ptyClosed {
		return
	}
	select {
	case s.ptyCh <- data:
	default:
		// Drop only if the PTY consumer is severely stalled so readLoop never deadlocks.
	}
}

func (s *ishSession) closePTY(err error) {
	s.ptyMu.Lock()
	if s.ptyCh == nil || s.ptyClosed {
		s.ptyMu.Unlock()
		return
	}
	s.ptyClosed = true
	ch := s.ptyCh
	w := s.ptyW
	s.ptyMu.Unlock()
	close(ch)
	if err != nil && w != nil {
		_ = w.CloseWithError(err)
	}
}

type ishExit struct {
	code int
	err  error
}

type ishRuntime struct {
	workspaceHost string
	ready         chan struct{}
	bootErr       error

	writeMu sync.Mutex
	inW     *os.File

	mu       sync.Mutex
	deadErr  error
	nextID   atomic.Uint32
	sessions map[uint32]*ishSession
}

var (
	globalISHOnce sync.Once
	globalISH     *ishRuntime
)

func startIOSLinux(appHome, bundlePath, workspace string) {
	globalISHOnce.Do(func() {
		rt := &ishRuntime{
			workspaceHost: workspace,
			ready:         make(chan struct{}),
			sessions:      map[uint32]*ishSession{},
		}
		globalISH = rt
		go rt.boot(appHome, bundlePath)
	})
}

func (rt *ishRuntime) boot(appHome, bundlePath string) {
	defer close(rt.ready)
	setIOSLinuxStatus("setting up Linux · preparing rootfs")
	_, _ = fmt.Fprintf(os.Stderr, "ish: preparing Alpine Linux rootfs (bundle=%s)\n", bundlePath)
	rootfsDir := filepath.Join(appHome, "Library", "linux", "fs")
	dataDir := filepath.Join(rootfsDir, "data")
	marker := filepath.Join(rootfsDir, ".orb-ish-ready-v2")
	tgz := filepath.Join(bundlePath, "alpine-rootfs.tar.gz")

	wantDigest, digestErr := fileSHA256(tgz)
	haveDigest, markerErr := os.ReadFile(marker)
	needsUnpack := markerErr != nil || (digestErr == nil && strings.TrimSpace(string(haveDigest)) != wantDigest)

	if needsUnpack {
		if digestErr != nil {
			rt.bootErr = fmt.Errorf("bundled Linux rootfs missing: %w", digestErr)
			setIOSLinuxStatus("Linux unavailable · rootfs missing")
			return
		}
		setIOSLinuxStatus("setting up Linux · unpacking Alpine")
		staging := filepath.Join(appHome, "Library", "linux", "staging")
		_ = os.RemoveAll(staging)
		if err := extractTarGz(tgz, staging); err != nil {
			rt.bootErr = fmt.Errorf("unpack Linux rootfs: %w", err)
			setIOSLinuxStatus("Linux setup failed · " + err.Error())
			return
		}
		_ = os.RemoveAll(rootfsDir)
		if err := os.MkdirAll(filepath.Dir(rootfsDir), 0o755); err != nil {
			rt.bootErr = err
			setIOSLinuxStatus("Linux setup failed · " + err.Error())
			return
		}
		if err := os.Rename(filepath.Join(staging, "fs"), rootfsDir); err != nil {
			rt.bootErr = err
			setIOSLinuxStatus("Linux setup failed · " + err.Error())
			return
		}
		_ = os.RemoveAll(staging)
		_ = os.WriteFile(marker, []byte(wantDigest+"\n"), 0o600)
	}

	setIOSLinuxStatus("setting up Linux · booting kernel")
	inR, inW, err := os.Pipe()
	if err != nil {
		rt.bootErr = err
		setIOSLinuxStatus("Linux boot failed · " + err.Error())
		return
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		_ = inR.Close()
		_ = inW.Close()
		rt.bootErr = err
		setIOSLinuxStatus("Linux boot failed · " + err.Error())
		return
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		_ = inR.Close()
		_ = inW.Close()
		_ = outR.Close()
		_ = outW.Close()
		rt.bootErr = err
		setIOSLinuxStatus("Linux boot failed · " + err.Error())
		return
	}
	// Drain guest stderr to app stderr so kernel logs never block the pipe.
	go func() {
		_, _ = io.Copy(os.Stderr, errR)
		_ = errR.Close()
	}()

	if err := rt.initKernel(dataDir, inR, outW, errW); err != nil {
		_ = inR.Close()
		_ = inW.Close()
		_ = outR.Close()
		_ = outW.Close()
		_ = errW.Close()
		rt.bootErr = err
		setIOSLinuxStatus("Linux boot failed · " + err.Error())
		return
	}
	rt.inW = inW

	readyCh := make(chan error, 1)
	go rt.readLoop(outR, readyCh)

	select {
	case err := <-readyCh:
		if err != nil {
			rt.bootErr = err
			_, _ = fmt.Fprintf(os.Stderr, "ish: boot failed: %v\n", err)
			setIOSLinuxStatus("Linux boot failed · " + err.Error())
			return
		}
		_, _ = fmt.Fprintf(os.Stderr, "ish: Alpine ARM64 Linux kernel ready (/workspace -> %s)\n", rt.workspaceHost)
		setIOSLinuxStatus("")
	case <-time.After(15 * time.Second):
		rt.bootErr = errors.New("Linux supervisor timed out waiting for ready")
		_, _ = fmt.Fprintf(os.Stderr, "ish: supervisor ready timeout\n")
		setIOSLinuxStatus("Linux boot timed out")
	}
}

// initKernel pins the goroutine to one OS thread while initializing iSH's thread-local `current`
// task across become_init, mounts, stdio, chdir, execve, and task_start.
func (rt *ishRuntime) initKernel(dataDir string, inR, outW, errW *os.File) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	cData := C.CString(dataDir)
	defer C.free(unsafe.Pointer(cData))
	if rc := C.orb_ish_mount_fakefs(cData); rc < 0 {
		return fmt.Errorf("mount rootfs (%d)", int(rc))
	}
	if rc := C.orb_ish_become_init(); rc < 0 {
		return fmt.Errorf("init (%d)", int(rc))
	}
	if rc := C.orb_ish_mount_kernel_fs(); rc < 0 {
		return fmt.Errorf("proc/devpts (%d)", int(rc))
	}
	cWS := C.CString(rt.workspaceHost)
	cMP := C.CString("/workspace")
	rcWS := C.orb_ish_mount_realfs(cWS, cMP)
	C.free(unsafe.Pointer(cWS))
	C.free(unsafe.Pointer(cMP))
	if rcWS < 0 {
		return fmt.Errorf("mount workspace (%d)", int(rcWS))
	}

	dupIn, err := syscall.Dup(int(inR.Fd()))
	if err != nil {
		return fmt.Errorf("dup stdin: %w", err)
	}
	dupOut, err := syscall.Dup(int(outW.Fd()))
	if err != nil {
		_ = syscall.Close(dupIn)
		return fmt.Errorf("dup stdout: %w", err)
	}
	dupErr, err := syscall.Dup(int(errW.Fd()))
	if err != nil {
		_ = syscall.Close(dupIn)
		_ = syscall.Close(dupOut)
		return fmt.Errorf("dup stderr: %w", err)
	}
	_ = inR.Close()
	_ = outW.Close()
	_ = errW.Close()
	if rc := C.orb_ish_install_pipe_stdio(C.int(dupIn), C.int(dupOut), C.int(dupErr)); rc < 0 {
		return fmt.Errorf("stdio (%d)", int(rc))
	}

	cChdir := C.CString("/workspace")
	rcChdir := C.orb_ish_chdir(cChdir)
	C.free(unsafe.Pointer(cChdir))
	if rcChdir < 0 {
		return fmt.Errorf("chdir /workspace (%d)", int(rcChdir))
	}

	cPath := C.CString("/sbin/orb-supervisor")
	argvPacked := []byte("/sbin/orb-supervisor\x00\x00")
	envpPacked := []byte(
		"PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin\x00" +
			"HOME=/workspace\x00" +
			"TMPDIR=/tmp\x00" +
			"TERM=xterm-256color\x00" +
			"LANG=C.UTF-8\x00" +
			"SSL_CERT_FILE=/etc/ssl/certs/ca-certificates.crt\x00" +
			"GIT_SSL_CAINFO=/etc/ssl/certs/ca-certificates.crt\x00\x00",
	)
	rcExec := C.orb_ish_execve(
		cPath,
		1, (*C.char)(unsafe.Pointer(&argvPacked[0])),
		7, (*C.char)(unsafe.Pointer(&envpPacked[0])),
	)
	C.free(unsafe.Pointer(cPath))
	if rcExec < 0 {
		return fmt.Errorf("exec supervisor (%d)", int(rcExec))
	}
	if rc := C.orb_ish_task_start(); rc < 0 {
		return fmt.Errorf("task_start (%d)", int(rc))
	}
	return nil
}

func (rt *ishRuntime) readLoop(r *os.File, readyCh chan<- error) {
	br := bufio.NewReaderSize(r, 64<<10)
	readySent := false
	var hdr [9]byte
	for {
		if _, err := io.ReadFull(br, hdr[:]); err != nil {
			if !readySent {
				readyCh <- err
			}
			rt.failAll(err)
			return
		}
		op := hdr[0]
		id := binary.LittleEndian.Uint32(hdr[1:5])
		n := binary.LittleEndian.Uint32(hdr[5:9])
		var payload []byte
		if n > 0 {
			if n > 4<<20 {
				err := errors.New("oversized supervisor frame")
				if !readySent {
					readyCh <- err
				}
				rt.failAll(err)
				return
			}
			payload = make([]byte, n)
			if _, err := io.ReadFull(br, payload); err != nil {
				if !readySent {
					readyCh <- err
				}
				rt.failAll(err)
				return
			}
		}
		switch op {
		case ishOpReady:
			if !readySent {
				readySent = true
				readyCh <- nil
			}
		case ishOpData:
			rt.mu.Lock()
			s := rt.sessions[id]
			rt.mu.Unlock()
			if s != nil {
				if s.onData != nil {
					s.onData(payload)
				}
				if s.ptyCh != nil {
					s.sendPTY(payload)
				}
			}
		case ishOpExit:
			code := 0
			if len(payload) >= 4 {
				code = int(int32(binary.LittleEndian.Uint32(payload[:4])))
			}
			rt.finishSession(id, ishExit{code: code})
		case ishOpErr:
			rt.finishSession(id, ishExit{err: errors.New(string(payload))})
		}
	}
}

func (rt *ishRuntime) finishSession(id uint32, res ishExit) {
	rt.mu.Lock()
	s := rt.sessions[id]
	delete(rt.sessions, id)
	rt.mu.Unlock()
	if s == nil {
		return
	}
	s.closePTY(res.err)
	select {
	case s.done <- res:
	default:
	}
}

func (rt *ishRuntime) failAll(err error) {
	rt.mu.Lock()
	if rt.deadErr == nil {
		rt.deadErr = err
	}
	all := rt.sessions
	rt.sessions = map[uint32]*ishSession{}
	rt.mu.Unlock()
	setIOSLinuxStatus("Linux unavailable · " + err.Error())
	for _, s := range all {
		s.closePTY(err)
		select {
		case s.done <- ishExit{err: err}:
		default:
		}
	}
}

func (rt *ishRuntime) sendFrame(op byte, id uint32, payload []byte) error {
	rt.writeMu.Lock()
	defer rt.writeMu.Unlock()
	if rt.inW == nil {
		return errors.New("Linux kernel not running")
	}
	var hdr [9]byte
	hdr[0] = op
	binary.LittleEndian.PutUint32(hdr[1:5], id)
	binary.LittleEndian.PutUint32(hdr[5:9], uint32(len(payload)))
	if _, err := rt.inW.Write(hdr[:]); err != nil {
		return err
	}
	if len(payload) > 0 {
		if _, err := rt.inW.Write(payload); err != nil {
			return err
		}
	}
	return nil
}

func (rt *ishRuntime) waitReady(ctx context.Context) error {
	select {
	case <-rt.ready:
		if rt.bootErr != nil {
			return rt.bootErr
		}
		rt.mu.Lock()
		dead := rt.deadErr
		rt.mu.Unlock()
		return dead
	case <-ctx.Done():
		return ctx.Err()
	}
}

// hostToGuestPath maps the iOS app's real Documents/workspace path to /workspace inside Linux.
func (rt *ishRuntime) hostToGuestPath(cwd string) string {
	clean := filepath.Clean(cwd)
	ws := filepath.Clean(rt.workspaceHost)
	if clean == ws {
		return "/workspace"
	}
	if rest, ok := strings.CutPrefix(clean, ws+"/"); ok {
		return "/workspace/" + rest
	}
	if clean == "/workspace" || strings.HasPrefix(clean, "/workspace/") {
		return clean
	}
	return "/workspace"
}

func packLinuxEnv(extra map[string]string) []byte {
	var buf bytes.Buffer
	base := map[string]string{
		"PATH":           "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin",
		"HOME":           "/workspace",
		"TMPDIR":         "/tmp",
		"TERM":           "xterm-256color",
		"LANG":           "C.UTF-8",
		"SSL_CERT_FILE":  "/etc/ssl/certs/ca-certificates.crt",
		"GIT_SSL_CAINFO": "/etc/ssl/certs/ca-certificates.crt",
	}
	for k, v := range extra {
		// Pass Orb session metadata and custom vars, never host macOS/iOS PATH/HOME/DYLD_*.
		if k == "PATH" || k == "HOME" || strings.HasPrefix(k, "DYLD_") || strings.HasPrefix(k, "XPC_") || strings.HasPrefix(k, "CF") {
			continue
		}
		base[k] = v
	}
	for k, v := range base {
		buf.WriteString(k)
		buf.WriteByte('=')
		buf.WriteString(v)
		buf.WriteByte(0)
	}
	return buf.Bytes()
}

type ishBashOperations struct {
	rt *ishRuntime
}

func (b ishBashOperations) Exec(ctx context.Context, command, cwd string, opts tools.BashExecOptions) (tools.BashExecResult, error) {
	if opts.Timeout != nil && *opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(*opts.Timeout*float64(time.Second)))
		defer cancel()
	}
	if err := b.rt.waitReady(ctx); err != nil {
		return tools.BashExecResult{}, fmt.Errorf("embedded Linux unavailable: %w", err)
	}
	guestCWD := b.rt.hostToGuestPath(cwd)
	envBytes := packLinuxEnv(opts.Env)
	if len(command) > 65500 {
		return tools.BashExecResult{}, errors.New("command exceeds 65KB limit")
	}
	if len(envBytes) > 65000 {
		envBytes = envBytes[:65000]
	}

	var pay bytes.Buffer
	var lens [6]byte
	binary.LittleEndian.PutUint16(lens[0:2], uint16(len(guestCWD)))
	binary.LittleEndian.PutUint16(lens[2:4], uint16(len(command)))
	binary.LittleEndian.PutUint16(lens[4:6], uint16(len(envBytes)))
	pay.Write(lens[:])
	pay.WriteString(guestCWD)
	pay.WriteString(command)
	pay.Write(envBytes)

	id := b.rt.nextID.Add(1)
	sess := &ishSession{onData: opts.OnData, done: make(chan ishExit, 1)}
	b.rt.mu.Lock()
	b.rt.sessions[id] = sess
	b.rt.mu.Unlock()

	if err := b.rt.sendFrame(ishOpExec, id, pay.Bytes()); err != nil {
		b.rt.finishSession(id, ishExit{err: err})
		return tools.BashExecResult{}, err
	}

	select {
	case res := <-sess.done:
		if res.err != nil {
			return tools.BashExecResult{}, res.err
		}
		code := res.code
		return tools.BashExecResult{ExitCode: &code}, nil
	case <-ctx.Done():
		_ = b.rt.sendFrame(ishOpKill, id, nil)
		select {
		case <-sess.done:
		case <-time.After(2 * time.Second):
			b.rt.finishSession(id, ishExit{err: ctx.Err()})
		}
		return tools.BashExecResult{}, ctx.Err()
	}
}

func iosBashOperations() tools.BashOperations {
	if globalISH == nil {
		return nil
	}
	return ishBashOperations{rt: globalISH}
}

type ishPTYConn struct {
	rt     *ishRuntime
	id     uint32
	r      *io.PipeReader
	closed atomic.Bool
}

func (p *ishPTYConn) Read(b []byte) (int, error) { return p.r.Read(b) }
func (p *ishPTYConn) Write(b []byte) (int, error) {
	if p.closed.Load() {
		return 0, io.ErrClosedPipe
	}
	// Chunk writes well below the supervisor's 256 KiB MAX_PAYLOAD frame limit.
	const maxChunk = 64 << 10
	written := 0
	for len(b) > 0 {
		n := min(len(b), maxChunk)
		if err := p.rt.sendFrame(ishOpWrite, p.id, b[:n]); err != nil {
			return written, err
		}
		written += n
		b = b[n:]
	}
	return written, nil
}
func (p *ishPTYConn) Close() error {
	if p.closed.Swap(true) {
		return nil
	}
	_ = p.rt.sendFrame(ishOpKill, p.id, nil)
	p.rt.finishSession(p.id, ishExit{})
	return p.r.Close()
}

func openIOSTerminal(cwd string, cols, rows uint16) (io.ReadWriteCloser, func(cols, rows uint16) error, error) {
	if globalISH == nil {
		return nil, nil, errors.New("embedded Linux not initialized")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := globalISH.waitReady(ctx); err != nil {
		return nil, nil, err
	}
	guestCWD := globalISH.hostToGuestPath(cwd)
	envBytes := packLinuxEnv(nil)
	var pay bytes.Buffer
	var hdr [8]byte
	binary.LittleEndian.PutUint16(hdr[0:2], max(cols, 20))
	binary.LittleEndian.PutUint16(hdr[2:4], max(rows, 5))
	binary.LittleEndian.PutUint16(hdr[4:6], uint16(len(guestCWD)))
	binary.LittleEndian.PutUint16(hdr[6:8], uint16(len(envBytes)))
	pay.Write(hdr[:])
	pay.WriteString(guestCWD)
	pay.Write(envBytes)

	pr, pw := io.Pipe()
	ptyCh := make(chan []byte, 256)
	id := globalISH.nextID.Add(1)
	sess := &ishSession{ptyCh: ptyCh, ptyW: pw, done: make(chan ishExit, 1)}
	globalISH.mu.Lock()
	globalISH.sessions[id] = sess
	globalISH.mu.Unlock()

	go func() {
		defer func() { _ = pw.Close() }()
		for chunk := range ptyCh {
			if _, err := pw.Write(chunk); err != nil {
				return
			}
		}
	}()

	if err := globalISH.sendFrame(ishOpPTY, id, pay.Bytes()); err != nil {
		globalISH.finishSession(id, ishExit{err: err})
		_ = pr.Close()
		return nil, nil, err
	}
	conn := &ishPTYConn{rt: globalISH, id: id, r: pr}
	resize := func(c, r uint16) error {
		var sz [4]byte
		binary.LittleEndian.PutUint16(sz[0:2], max(c, 20))
		binary.LittleEndian.PutUint16(sz[2:4], max(r, 5))
		return globalISH.sendFrame(ishOpResize, id, sz[:])
	}
	return conn, resize, nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractTarGz(src, dst string) error {
	f, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer func() { _ = gz.Close() }()
	tr := tar.NewReader(gz)
	cleanDst := filepath.Clean(dst)
	if err := os.MkdirAll(cleanDst, 0o755); err != nil {
		return err
	}
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		target := filepath.Join(cleanDst, filepath.Clean("/"+hdr.Name))
		if target != cleanDst && !strings.HasPrefix(target, cleanDst+string(filepath.Separator)) {
			return fmt.Errorf("unsafe archive path %q", hdr.Name)
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, os.FileMode(hdr.Mode)&0o777|0o700); err != nil {
				return err
			}
		case tar.TypeReg, tar.TypeRegA:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, os.FileMode(hdr.Mode)&0o777|0o600)
			if err != nil {
				return err
			}
			_, cpErr := io.Copy(out, tr)
			clErr := out.Close()
			if cpErr != nil {
				return cpErr
			}
			if clErr != nil {
				return clErr
			}
		case tar.TypeSymlink:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return err
			}
			_ = os.Remove(target)
			if err := os.Symlink(hdr.Linkname, target); err != nil {
				return err
			}
		}
	}
}
