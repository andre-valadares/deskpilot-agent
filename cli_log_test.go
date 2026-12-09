package main

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestLastLines(t *testing.T) {
	cases := []struct {
		in   string
		n    int
		want string
	}{
		{"a\nb\nc\n", 2, "b\nc\n"},
		{"a\nb\nc\n", 3, "a\nb\nc\n"},
		{"a\nb\nc\n", 10, "a\nb\nc\n"},
		{"a\nb\nc", 1, "c"}, // sem quebra final
		{"", 5, ""},
	}
	for _, c := range cases {
		if got := string(lastLines([]byte(c.in), c.n)); got != c.want {
			t.Errorf("lastLines(%q, %d) = %q, want %q", c.in, c.n, got, c.want)
		}
	}
}

func TestWriteTailReturnsSize(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.log")
	os.WriteFile(path, []byte("1\n2\n3\n"), 0600)
	f, _ := os.Open(path)
	defer f.Close()
	var out bytes.Buffer
	size, err := writeTail(f, 2, &out)
	if err != nil || size != 6 || out.String() != "2\n3\n" {
		t.Fatalf("size=%d out=%q err=%v", size, out.String(), err)
	}
}

// syncBuf: o follow escreve numa goroutine e o teste lê em outra.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) { s.mu.Lock(); defer s.mu.Unlock(); return s.b.Write(p) }
func (s *syncBuf) String() string              { s.mu.Lock(); defer s.mu.Unlock(); return s.b.String() }

func waitFor(t *testing.T, buf *syncBuf, want string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for buf.String() != want {
		if time.Now().After(deadline) {
			t.Fatalf("got %q, want %q", buf.String(), want)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestFollowLogAppendAndTruncate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent.log")
	os.WriteFile(path, []byte("antigo\n"), 0600)

	var out syncBuf
	stop := make(chan struct{})
	done := make(chan error)
	go func() { done <- followLog(path, 7, &out, stop, 10*time.Millisecond) }()

	f, _ := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0600)
	f.WriteString("novo\n")
	f.Close()
	waitFor(t, &out, "novo\n")

	// Arquivo recriado menor (reinstalação): recomeça do início
	os.WriteFile(path, []byte("x\n"), 0600)
	waitFor(t, &out, "novo\nx\n")

	close(stop)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
