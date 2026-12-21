package onboarding

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testBlob(n int) ([]byte, string) {
	data := make([]byte, n)
	for i := range data {
		data[i] = byte(i*7 + i/251)
	}
	sum := sha256.Sum256(data)
	return data, hex.EncodeToString(sum[:])
}

type fileServer struct {
	data        []byte
	ignoreRange bool
	cutAfter    int
	cutTimes    int
	stallAfter  int
	status      int
	requests    atomic.Int32
	lastRange   atomic.Value
}

func (s *fileServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.requests.Add(1)
	s.lastRange.Store(r.Header.Get("Range"))
	if s.status != 0 {
		w.WriteHeader(s.status)
		return
	}
	start := 0
	if rng := r.Header.Get("Range"); rng != "" && !s.ignoreRange {
		v := strings.TrimSuffix(strings.TrimPrefix(rng, "bytes="), "-")
		n, _ := strconv.Atoi(v)
		if n >= len(s.data) {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(s.data)))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		start = n
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", n, len(s.data)-1, len(s.data)))
		w.Header().Set("Content-Length", strconv.Itoa(len(s.data)-n))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.Header().Set("Content-Length", strconv.Itoa(len(s.data)))
		w.WriteHeader(http.StatusOK)
	}
	body := s.data[start:]
	if s.stallAfter > 0 && s.stallAfter < len(body) {
		w.Write(body[:s.stallAfter])
		w.(http.Flusher).Flush()
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
		return
	}
	if s.cutAfter > 0 && s.cutAfter < len(body) && (s.cutTimes == 0 || int(s.requests.Load()) <= s.cutTimes) {
		w.Write(body[:s.cutAfter])
		w.(http.Flusher).Flush()
		panic(http.ErrAbortHandler)
	}
	w.Write(body)
}

func spec(t *testing.T, url string, data []byte, sum string) DownloadSpec {
	return DownloadSpec{URL: url, Dest: filepath.Join(t.TempDir(), "models", "m.gguf"), Size: int64(len(data)), SHA256: sum}
}

func checkFile(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("file content differs: got %d bytes, want %d", len(got), len(want))
	}
	if _, err := os.Stat(path + ".part"); !os.IsNotExist(err) {
		t.Fatal("unfinished download left behind")
	}
}

func TestDownloadFresh(t *testing.T) {
	data, sum := testBlob(3<<20 + 17)
	srv := httptest.NewServer(&fileServer{data: data})
	defer srv.Close()
	s := spec(t, srv.URL+"/m.gguf", data, sum)
	var last Progress
	checked := false
	err := Download(context.Background(), s, func(p Progress) {
		last = p
		if p.Checking {
			checked = true
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	checkFile(t, s.Dest, data)
	if !checked || last.Done != int64(len(data)) || last.Total != int64(len(data)) {
		t.Fatalf("progress: last=%+v checked=%v", last, checked)
	}
}

func TestDownloadResumes(t *testing.T) {
	data, sum := testBlob(2<<20 + 5)
	fs := &fileServer{data: data}
	srv := httptest.NewServer(fs)
	defer srv.Close()
	s := spec(t, srv.URL, data, sum)
	os.MkdirAll(filepath.Dir(s.Dest), 0o700)
	os.WriteFile(s.Dest+".part", data[:1000], 0o600)
	if err := Download(context.Background(), s, nil); err != nil {
		t.Fatal(err)
	}
	if got := fs.lastRange.Load(); got != "bytes=1000-" {
		t.Fatalf("Range header = %v", got)
	}
	checkFile(t, s.Dest, data)
}

func TestDownloadServerIgnoringRangeDoesNotDuplicate(t *testing.T) {
	data, sum := testBlob(1<<20 + 3)
	srv := httptest.NewServer(&fileServer{data: data, ignoreRange: true})
	defer srv.Close()
	s := spec(t, srv.URL, data, sum)
	os.MkdirAll(filepath.Dir(s.Dest), 0o700)
	os.WriteFile(s.Dest+".part", data[:5000], 0o600)
	if err := Download(context.Background(), s, nil); err != nil {
		t.Fatal(err)
	}
	checkFile(t, s.Dest, data)
}

func TestDownloadCompletePartIsVerified(t *testing.T) {
	data, sum := testBlob(4096)
	srv := httptest.NewServer(&fileServer{data: data})
	defer srv.Close()
	s := spec(t, srv.URL, data, sum)
	os.MkdirAll(filepath.Dir(s.Dest), 0o700)
	os.WriteFile(s.Dest+".part", data, 0o600)
	if err := Download(context.Background(), s, nil); err != nil {
		t.Fatal(err)
	}
	checkFile(t, s.Dest, data)
}

func TestDownloadOversizedPartStartsOver(t *testing.T) {
	data, sum := testBlob(8192)
	srv := httptest.NewServer(&fileServer{data: data})
	defer srv.Close()
	s := spec(t, srv.URL, data, sum)
	os.MkdirAll(filepath.Dir(s.Dest), 0o700)
	os.WriteFile(s.Dest+".part", append(append([]byte{}, data...), data[:100]...), 0o600)
	if err := Download(context.Background(), s, nil); err != nil {
		t.Fatal(err)
	}
	checkFile(t, s.Dest, data)
}

func TestDownloadExistingFileSkipsNetwork(t *testing.T) {
	data, sum := testBlob(1000)
	fs := &fileServer{data: data}
	srv := httptest.NewServer(fs)
	defer srv.Close()
	s := spec(t, srv.URL, data, sum)
	os.MkdirAll(filepath.Dir(s.Dest), 0o700)
	os.WriteFile(s.Dest, data, 0o600)
	if err := Download(context.Background(), s, nil); err != nil {
		t.Fatal(err)
	}
	if fs.requests.Load() != 0 {
		t.Fatal("downloaded again although the file was complete")
	}
}

func TestDownloadReplacesDamagedExistingFile(t *testing.T) {
	data, sum := testBlob(3000)
	fs := &fileServer{data: data}
	srv := httptest.NewServer(fs)
	defer srv.Close()
	s := spec(t, srv.URL, data, sum)
	os.MkdirAll(filepath.Dir(s.Dest), 0o700)
	os.WriteFile(s.Dest, make([]byte, len(data)), 0o600)
	if err := Download(context.Background(), s, nil); err != nil {
		t.Fatal(err)
	}
	checkFile(t, s.Dest, data)
	if fs.requests.Load() != 1 {
		t.Fatalf("requests = %d", fs.requests.Load())
	}
}

func TestDownloadDamagedFileIsDeleted(t *testing.T) {
	data, _ := testBlob(5000)
	srv := httptest.NewServer(&fileServer{data: data})
	defer srv.Close()
	s := spec(t, srv.URL, data, strings.Repeat("0", 64))
	err := Download(context.Background(), s, nil)
	if err == nil || !strings.Contains(err.Error(), "damaged") {
		t.Fatalf("err = %v", err)
	}
	if _, err := os.Stat(s.Dest + ".part"); !os.IsNotExist(err) {
		t.Fatal("damaged download kept")
	}
	if _, err := os.Stat(s.Dest); !os.IsNotExist(err) {
		t.Fatal("damaged file installed")
	}
}

func noRetries(t *testing.T) {
	old := retryDelays
	retryDelays = nil
	t.Cleanup(func() { retryDelays = old })
}

func TestDownloadRetriesByItself(t *testing.T) {
	old := retryDelays
	retryDelays = []time.Duration{10 * time.Millisecond, 10 * time.Millisecond}
	defer func() { retryDelays = old }()
	data, sum := testBlob(1<<20 + 77)
	fs := &fileServer{data: data, cutAfter: 300000, cutTimes: 2}
	srv := httptest.NewServer(fs)
	defer srv.Close()
	s := spec(t, srv.URL, data, sum)
	if err := Download(context.Background(), s, nil); err != nil {
		t.Fatal(err)
	}
	checkFile(t, s.Dest, data)
	if fs.requests.Load() != 3 {
		t.Fatalf("requests = %d, want 3", fs.requests.Load())
	}
}

func TestDownloadInterruptedThenResumed(t *testing.T) {
	noRetries(t)
	data, sum := testBlob(1<<20 + 77)
	fs := &fileServer{data: data, cutAfter: 300000}
	srv := httptest.NewServer(fs)
	defer srv.Close()
	s := spec(t, srv.URL, data, sum)
	err := Download(context.Background(), s, nil)
	if err == nil || !strings.Contains(err.Error(), "continue where it stopped") {
		t.Fatalf("err = %v", err)
	}
	if got := fileSize(s.Dest + ".part"); got == 0 {
		t.Fatal("partial download was not kept")
	}
	fs.cutAfter = 0
	if err := Download(context.Background(), s, nil); err != nil {
		t.Fatal(err)
	}
	checkFile(t, s.Dest, data)
}

func TestDownloadStallIsDetected(t *testing.T) {
	noRetries(t)
	old, oldCheck := StallTimeout, stallCheckInterval
	StallTimeout, stallCheckInterval = 400*time.Millisecond, 50*time.Millisecond
	defer func() { StallTimeout, stallCheckInterval = old, oldCheck }()
	data, sum := testBlob(1 << 20)
	srv := httptest.NewServer(&fileServer{data: data, stallAfter: 1000})
	defer srv.Close()
	s := spec(t, srv.URL, data, sum)
	start := time.Now()
	err := Download(context.Background(), s, nil)
	if err == nil || !strings.Contains(err.Error(), "stalled") {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("stall took %v to notice", time.Since(start))
	}
}

func TestDownloadHTTPErrors(t *testing.T) {
	noRetries(t)
	data, sum := testBlob(100)
	for status, want := range map[int]string{401: "Hugging Face account", 403: "Hugging Face account", 404: "no longer", 429: "busy", 500: "500"} {
		srv := httptest.NewServer(&fileServer{data: data, status: status})
		err := Download(context.Background(), spec(t, srv.URL, data, sum), nil)
		srv.Close()
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("HTTP %d: err = %v", status, err)
		}
	}
}

func TestDownloadNoInternet(t *testing.T) {
	noRetries(t)
	data, sum := testBlob(100)
	err := Download(context.Background(), spec(t, "http://synapse-test.invalid/m.gguf", data, sum), nil)
	if err == nil || !strings.Contains(err.Error(), "internet") {
		t.Fatalf("err = %v", err)
	}
}

func TestDownloadNotEnoughDisk(t *testing.T) {
	old := freeSpace
	freeSpace = func(string) (uint64, bool) { return 1000, true }
	defer func() { freeSpace = old }()
	data, sum := testBlob(100)
	fs := &fileServer{data: data}
	srv := httptest.NewServer(fs)
	defer srv.Close()
	err := Download(context.Background(), spec(t, srv.URL, data, sum), nil)
	if err == nil || !strings.Contains(err.Error(), "disk space") {
		t.Fatalf("err = %v", err)
	}
	if fs.requests.Load() != 0 {
		t.Fatal("started downloading without space")
	}
}

func TestDownloadCancel(t *testing.T) {
	data, sum := testBlob(1 << 20)
	srv := httptest.NewServer(&fileServer{data: data, stallAfter: 1000})
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	err := Download(ctx, spec(t, srv.URL, data, sum), nil)
	if err != context.Canceled {
		t.Fatalf("err = %v", err)
	}
}

func TestFreeSpaceWorks(t *testing.T) {
	free, ok := FreeSpace(t.TempDir())
	if !ok || free == 0 {
		t.Fatalf("FreeSpace = %d, %v", free, ok)
	}
}

func TestContentRangeStart(t *testing.T) {
	for h, want := range map[string]int64{"bytes 100-199/200": 100, "bytes 0-9/10": 0} {
		if got, ok := contentRangeStart(h); !ok || got != want {
			t.Errorf("%q = %d, %v", h, got, ok)
		}
	}
	for _, h := range []string{"", "bytes */200", "items 1-2/3", "bytes x-1/2"} {
		if _, ok := contentRangeStart(h); ok {
			t.Errorf("%q accepted", h)
		}
	}
}
