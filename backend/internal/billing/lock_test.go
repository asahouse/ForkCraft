package billing

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const lockTestUser = "11111111-1111-4111-8111-111111111111"

// fakeRedisServer is a minimal RESP TCP server supporting AUTH, PING,
// SET key val NX PX ms and the compare-and-delete EVAL used by redisLocker.
type fakeRedisServer struct {
	ln       net.Listener
	password string

	mu   sync.Mutex
	keys map[string]fakeRedisEntry
}

type fakeRedisEntry struct {
	value     string
	expiresAt time.Time
}

func newFakeRedisServer(t *testing.T, password string) *fakeRedisServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	s := &fakeRedisServer{ln: ln, password: password, keys: make(map[string]fakeRedisEntry)}
	go s.serve()
	t.Cleanup(func() { ln.Close() })
	return s
}

func (s *fakeRedisServer) addr() string {
	return s.ln.Addr().String()
}

func (s *fakeRedisServer) serve() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return
		}
		go s.handle(conn)
	}
}

func (s *fakeRedisServer) handle(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	authed := s.password == ""
	for {
		args, err := readRESPCommand(reader)
		if err != nil {
			return
		}
		if len(args) == 0 {
			return
		}
		switch strings.ToUpper(args[0]) {
		case "AUTH":
			if len(args) == 2 && args[1] == s.password {
				authed = true
				io.WriteString(conn, "+OK\r\n")
			} else {
				io.WriteString(conn, "-ERR invalid password\r\n")
			}
		case "PING":
			io.WriteString(conn, "+PONG\r\n")
		case "SET":
			if !authed {
				io.WriteString(conn, "-NOAUTH Authentication required.\r\n")
				continue
			}
			// SET key value NX PX ms
			if len(args) != 6 || strings.ToUpper(args[3]) != "NX" || strings.ToUpper(args[4]) != "PX" {
				io.WriteString(conn, "-ERR syntax error\r\n")
				continue
			}
			ms, err := strconv.Atoi(args[5])
			if err != nil {
				io.WriteString(conn, "-ERR invalid PX\r\n")
				continue
			}
			s.mu.Lock()
			cur, held := s.keys[args[1]]
			if held && cur.expiresAt.After(time.Now()) {
				s.mu.Unlock()
				io.WriteString(conn, "*-1\r\n")
				continue
			}
			s.keys[args[1]] = fakeRedisEntry{value: args[2], expiresAt: time.Now().Add(time.Duration(ms) * time.Millisecond)}
			s.mu.Unlock()
			io.WriteString(conn, "+OK\r\n")
		case "EVAL":
			if !authed {
				io.WriteString(conn, "-NOAUTH Authentication required.\r\n")
				continue
			}
			// EVAL script 1 key token
			if len(args) != 5 || args[2] != "1" {
				io.WriteString(conn, "-ERR syntax error\r\n")
				continue
			}
			s.mu.Lock()
			cur, held := s.keys[args[3]]
			deleted := 0
			if held && cur.value == args[4] && cur.expiresAt.After(time.Now()) {
				delete(s.keys, args[3])
				deleted = 1
			}
			s.mu.Unlock()
			fmt.Fprintf(conn, ":%d\r\n", deleted)
		default:
			io.WriteString(conn, "-ERR unknown command\r\n")
		}
	}
}

func (s *fakeRedisServer) keyValue(key string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur, held := s.keys[key]
	if !held || !cur.expiresAt.After(time.Now()) {
		return "", false
	}
	return cur.value, true
}

func readRESPCommand(r *bufio.Reader) ([]string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	line = strings.TrimRight(line, "\r\n")
	if len(line) == 0 || line[0] != '*' {
		return nil, errors.New("expected array")
	}
	n, err := strconv.Atoi(line[1:])
	if err != nil || n <= 0 {
		return nil, errors.New("invalid array length")
	}
	args := make([]string, 0, n)
	for i := 0; i < n; i++ {
		hdr, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		hdr = strings.TrimRight(hdr, "\r\n")
		if len(hdr) == 0 || hdr[0] != '$' {
			return nil, errors.New("expected bulk string")
		}
		size, err := strconv.Atoi(hdr[1:])
		if err != nil || size < 0 {
			return nil, errors.New("invalid bulk length")
		}
		buf := make([]byte, size+2)
		if _, err := io.ReadFull(r, buf); err != nil {
			return nil, err
		}
		args = append(args, string(buf[:size]))
	}
	return args, nil
}

func mustAcquire(t *testing.T, locker RunLocker, user string, ttl time.Duration) func() {
	t.Helper()
	release, ok, err := locker.Acquire(context.Background(), user, ttl)
	if err != nil || !ok {
		t.Fatalf("Acquire(%s) = ok=%v err=%v, want acquired", user, ok, err)
	}
	if release == nil {
		t.Fatal("Acquire returned nil release")
	}
	return release
}

func assertRejected(t *testing.T, locker RunLocker, user string, ttl time.Duration) {
	t.Helper()
	release, ok, err := locker.Acquire(context.Background(), user, ttl)
	if err != nil {
		t.Fatalf("Acquire(%s) unexpected error: %v", user, err)
	}
	if ok {
		release()
		t.Fatalf("Acquire(%s) succeeded while lock held, want rejection", user)
	}
}

func TestMemoryLockerConcurrentAcquireRejected(t *testing.T) {
	locker := NewMemoryLocker()
	release := mustAcquire(t, locker, lockTestUser, time.Minute)
	assertRejected(t, locker, lockTestUser, time.Minute)
	mustAcquire(t, locker, "other-user", time.Minute)()
	release()
}

func TestMemoryLockerReleaseUnlocksNextCaller(t *testing.T) {
	locker := NewMemoryLocker()
	release := mustAcquire(t, locker, lockTestUser, time.Minute)
	release()
	release() // idempotent
	mustAcquire(t, locker, lockTestUser, time.Minute)()
}

func TestMemoryLockerStaleReleaseDoesNotUnlockNewHolder(t *testing.T) {
	locker := NewMemoryLocker()
	releaseA := mustAcquire(t, locker, lockTestUser, time.Minute)
	releaseA()
	releaseB := mustAcquire(t, locker, lockTestUser, time.Minute)
	releaseA() // stale release must not delete B's lock
	assertRejected(t, locker, lockTestUser, time.Minute)
	releaseB()
	mustAcquire(t, locker, lockTestUser, time.Minute)()
}

func TestMemoryLockerTTLAutoExpiry(t *testing.T) {
	locker := NewMemoryLocker()
	mustAcquire(t, locker, lockTestUser, 20*time.Millisecond)
	assertRejected(t, locker, lockTestUser, time.Minute)
	time.Sleep(40 * time.Millisecond)
	mustAcquire(t, locker, lockTestUser, time.Minute)()
}

func TestMemoryLockerParallelHammerExactlyOneWinner(t *testing.T) {
	locker := NewMemoryLocker()
	var wg sync.WaitGroup
	var mu sync.Mutex
	winners := 0
	var winnerRelease func()
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, ok, err := locker.Acquire(context.Background(), lockTestUser, time.Minute)
			if err != nil {
				t.Errorf("Acquire error: %v", err)
				return
			}
			if ok {
				mu.Lock()
				winners++
				winnerRelease = release
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if winners != 1 {
		t.Fatalf("winners = %d, want exactly 1", winners)
	}
	winnerRelease()
	mustAcquire(t, locker, lockTestUser, time.Minute)()
}

func TestMemoryLockerValidation(t *testing.T) {
	locker := NewMemoryLocker()
	if _, _, err := locker.Acquire(context.Background(), "  ", time.Minute); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("empty user err = %v, want ErrUserNotFound", err)
	}
	if _, _, err := locker.Acquire(context.Background(), lockTestUser, 0); !errors.Is(err, ErrInvalidLockTTL) {
		t.Errorf("zero ttl err = %v, want ErrInvalidLockTTL", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := locker.Acquire(ctx, lockTestUser, time.Minute); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled ctx err = %v, want context.Canceled", err)
	}
}

func TestNewRunLockerUnconfiguredUsesMemory(t *testing.T) {
	locker := NewRunLocker("")
	if _, ok := locker.(*MemoryLocker); !ok {
		t.Fatalf("NewRunLocker(\"\") type = %T, want *MemoryLocker", locker)
	}
	release := mustAcquire(t, locker, lockTestUser, time.Minute)
	assertRejected(t, locker, lockTestUser, time.Minute)
	release()
	mustAcquire(t, locker, lockTestUser, time.Minute)()
}

func TestRunLockerRedisUnreachableFallsBackToMemory(t *testing.T) {
	// Reserve then immediately close a port so dialing it fails fast.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	ln.Close()

	locker := NewRunLocker(addr)
	release := mustAcquire(t, locker, lockTestUser, time.Minute)
	assertRejected(t, locker, lockTestUser, time.Minute)
	release()
	mustAcquire(t, locker, lockTestUser, time.Minute)()
}

func TestRedisLockerSetNXAndAtomicCompareAndDelete(t *testing.T) {
	srv := newFakeRedisServer(t, "")
	locker := NewRunLocker(srv.addr())
	key := runLockKeyPrefix + lockTestUser

	releaseA := mustAcquire(t, locker, lockTestUser, time.Minute)
	token, held := srv.keyValue(key)
	if !held || token == "" {
		t.Fatalf("redis key %s not held with token", key)
	}
	assertRejected(t, locker, lockTestUser, time.Minute)

	releaseA()
	if _, held := srv.keyValue(key); held {
		t.Fatalf("redis key %s still held after release", key)
	}

	releaseB := mustAcquire(t, locker, lockTestUser, time.Minute)
	releaseA() // stale release must not delete B's lock (Lua compare-and-delete)
	if _, held := srv.keyValue(key); !held {
		t.Fatal("stale release deleted the new holder's lock")
	}
	assertRejected(t, locker, lockTestUser, time.Minute)
	releaseB()
	mustAcquire(t, locker, lockTestUser, time.Minute)()
}

func TestRedisLockerTTLAutoExpiry(t *testing.T) {
	srv := newFakeRedisServer(t, "")
	locker := NewRunLocker(srv.addr())
	mustAcquire(t, locker, lockTestUser, 30*time.Millisecond)
	assertRejected(t, locker, lockTestUser, time.Minute)
	time.Sleep(60 * time.Millisecond)
	mustAcquire(t, locker, lockTestUser, time.Minute)()
}

func TestRedisLockerPasswordURL(t *testing.T) {
	srv := newFakeRedisServer(t, "secret-pass")
	locker := NewRunLocker("redis://:secret-pass@" + srv.addr())
	release := mustAcquire(t, locker, lockTestUser, time.Minute)
	if _, held := srv.keyValue(runLockKeyPrefix + lockTestUser); !held {
		t.Fatal("authenticated redis lock not stored")
	}
	assertRejected(t, locker, lockTestUser, time.Minute)
	release()
	if _, held := srv.keyValue(runLockKeyPrefix + lockTestUser); held {
		t.Fatal("authenticated redis lock not released")
	}
}

func TestRedisLockerAuthFailureFallsBackToMemory(t *testing.T) {
	srv := newFakeRedisServer(t, "correct-pass")
	locker := NewRunLocker("redis://:wrong-pass@" + srv.addr())
	release := mustAcquire(t, locker, lockTestUser, time.Minute)
	assertRejected(t, locker, lockTestUser, time.Minute)
	if _, held := srv.keyValue(runLockKeyPrefix + lockTestUser); held {
		t.Fatal("lock must not be stored in redis when auth fails")
	}
	release()
	mustAcquire(t, locker, lockTestUser, time.Minute)()
}

func TestParseRedisAddr(t *testing.T) {
	cases := []struct {
		raw      string
		host     string
		password string
		wantErr  bool
	}{
		{raw: "localhost:6379", host: "localhost:6379"},
		{raw: "redis-host", host: "redis-host:6379"},
		{raw: "redis://:pw@redis-host:6380", host: "redis-host:6380", password: "pw"},
		{raw: "redis://redis-host", host: "redis-host:6379"},
		{raw: "redis://", wantErr: true},
	}
	for _, tc := range cases {
		host, password, err := parseRedisAddr(tc.raw)
		if tc.wantErr {
			if err == nil {
				t.Errorf("parseRedisAddr(%q) expected error", tc.raw)
			}
			continue
		}
		if err != nil || host != tc.host || password != tc.password {
			t.Errorf("parseRedisAddr(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.raw, host, password, err, tc.host, tc.password)
		}
	}
}
