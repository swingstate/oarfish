package main

import (
	"context"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// localPage reports whether the app on the loopback port answers its page. A
// redirect and a request for a password count as an answer. Only the status
// line is read. The socket is made here: the worker carries no network package.
func localPage(ctx context.Context, port int, path string) bool {
	if ctx.Err() != nil || strings.ContainsAny(path, " \r\n") {
		return false
	}
	fd, err := syscall.Socket(syscall.AF_INET, syscall.SOCK_STREAM|syscall.SOCK_CLOEXEC, syscall.IPPROTO_TCP)
	if err != nil {
		return false
	}
	defer syscall.Close(fd)
	limit := syscall.NsecToTimeval(int64(5 * time.Second))
	if syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &limit) != nil ||
		syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_SNDTIMEO, &limit) != nil ||
		syscall.Connect(fd, &syscall.SockaddrInet4{Port: port, Addr: [4]byte{127, 0, 0, 1}}) != nil {
		return false
	}
	request := []byte("GET " + path + " HTTP/1.1\r\nHost: 127.0.0.1:" + strconv.Itoa(port) + "\r\nConnection: close\r\n\r\n")
	if n, err := syscall.Write(fd, request); err != nil || n != len(request) {
		return false
	}
	buf, have := make([]byte, len("HTTP/1.1 200")), 0
	for have < len(buf) {
		n, err := syscall.Read(fd, buf[have:])
		if err != nil || n <= 0 {
			return false
		}
		have += n
	}
	return answeredStatus(string(buf))
}
