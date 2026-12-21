package onboarding

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type Progress struct {
	Done     int64
	Total    int64
	Checking bool
}

type DownloadSpec struct {
	URL    string
	Dest   string
	Size   int64
	SHA256 string
}

type SetupError struct {
	Message string
	Err     error
	retry   bool
}

func (e *SetupError) Error() string { return e.Message }

func (e *SetupError) Unwrap() error { return e.Err }

var (
	StallTimeout             = 60 * time.Second
	stallCheckInterval       = time.Second
	retryDelays              = []time.Duration{3 * time.Second, 10 * time.Second}
	diskMargin         int64 = 200 << 20
	freeSpace                = FreeSpace
)

var httpClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout:   30 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		ForceAttemptHTTP2:     true,
	},
}

func Download(ctx context.Context, spec DownloadSpec, report func(Progress)) error {
	if report == nil {
		report = func(Progress) {}
	}
	if err := os.MkdirAll(filepath.Dir(spec.Dest), 0o700); err != nil {
		return &SetupError{Message: "Could not create the folder for the model: " + err.Error(), Err: err}
	}
	if info, err := os.Stat(spec.Dest); err == nil && info.Mode().IsRegular() && (spec.Size == 0 || info.Size() == spec.Size) {
		if spec.SHA256 == "" {
			report(Progress{Done: info.Size(), Total: info.Size()})
			return nil
		}
		report(Progress{Done: info.Size(), Total: info.Size(), Checking: true})
		sum, err := fileSHA256(ctx, spec.Dest)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err == nil && strings.EqualFold(sum, spec.SHA256) {
			report(Progress{Done: info.Size(), Total: info.Size()})
			return nil
		}
		if err := os.Remove(spec.Dest); err != nil {
			return &SetupError{Message: "The model file on disk is damaged and could not be replaced: " + err.Error(), Err: err}
		}
	}
	part := spec.Dest + ".part"
	have := fileSize(part)
	if spec.Size > 0 && have > spec.Size {
		if err := os.Remove(part); err != nil {
			return &SetupError{Message: "Could not remove an old unfinished download: " + err.Error(), Err: err}
		}
		have = 0
	}
	if spec.Size > 0 && have < spec.Size {
		need := spec.Size - have + diskMargin
		if free, ok := freeSpace(filepath.Dir(spec.Dest)); ok && free < uint64(need) {
			return &SetupError{Message: fmt.Sprintf("Not enough free disk space: the model needs %s but only %s is free. Free up some space or pick a smaller model, then try again.", FormatBytes(need), FormatBytes(int64(free)))}
		}
	}
	if spec.Size == 0 || have < spec.Size {
		if err := fetchWithRetries(ctx, spec, part, report); err != nil {
			return err
		}
	}
	got := fileSize(part)
	if spec.Size > 0 && got != spec.Size {
		return &SetupError{Message: fmt.Sprintf("The download stopped early (%s of %s). Try again and it will continue where it stopped.", FormatBytes(got), FormatBytes(spec.Size))}
	}
	if spec.SHA256 != "" {
		report(Progress{Done: got, Total: got, Checking: true})
		sum, err := fileSHA256(ctx, part)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return &SetupError{Message: "Could not check the downloaded file: " + err.Error(), Err: err}
		}
		if !strings.EqualFold(sum, spec.SHA256) {
			os.Remove(part)
			return &SetupError{Message: "The downloaded file was damaged, so Synapse deleted it. Try again to download it fresh."}
		}
	}
	if err := os.Rename(part, spec.Dest); err != nil {
		return &SetupError{Message: "Could not save the model file: " + err.Error(), Err: err}
	}
	report(Progress{Done: got, Total: got})
	return nil
}

func fetchWithRetries(ctx context.Context, spec DownloadSpec, part string, report func(Progress)) error {
	for attempt := 0; ; attempt++ {
		err := fetch(ctx, spec, part, fileSize(part), report, true)
		var setupErr *SetupError
		if err == nil || attempt >= len(retryDelays) || !errors.As(err, &setupErr) || !setupErr.retry {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(retryDelays[attempt]):
		}
	}
}

func fetch(parent context.Context, spec DownloadSpec, part string, have int64, report func(Progress), allowRestart bool) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, spec.URL, nil)
	if err != nil {
		return &SetupError{Message: "The download address is not valid: " + err.Error(), Err: err}
	}
	req.Header.Set("User-Agent", "synapse-terminal")
	if have > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", have))
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		if parent.Err() != nil {
			return parent.Err()
		}
		return networkError(spec.URL, err)
	}
	defer resp.Body.Close()

	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusPartialContent:
		start, ok := contentRangeStart(resp.Header.Get("Content-Range"))
		if !ok || start != have {
			if !allowRestart {
				return &SetupError{Message: "The download server sent the wrong part of the file. Try again in a few minutes."}
			}
			resp.Body.Close()
			os.Remove(part)
			return fetch(parent, spec, part, 0, report, false)
		}
		flags |= os.O_APPEND
	case http.StatusOK:
		have = 0
		flags |= os.O_TRUNC
	case http.StatusRequestedRangeNotSatisfiable:
		if spec.Size > 0 && have == spec.Size {
			return nil
		}
		if !allowRestart {
			return &SetupError{Message: "The download server could not continue the download. Try again in a few minutes."}
		}
		resp.Body.Close()
		os.Remove(part)
		return fetch(parent, spec, part, 0, report, false)
	case http.StatusUnauthorized, http.StatusForbidden:
		return &SetupError{Message: "This model can only be downloaded with a Hugging Face account. Pick a different model."}
	case http.StatusNotFound, http.StatusGone:
		return &SetupError{Message: "The model file is no longer at its download address. Pick a different model."}
	case http.StatusTooManyRequests:
		return &SetupError{Message: "The download server is busy. Wait a few minutes, then try again."}
	default:
		return &SetupError{Message: fmt.Sprintf("The download server answered with an error (%s). Try again in a few minutes.", resp.Status), retry: resp.StatusCode >= 500}
	}

	total := spec.Size
	if total == 0 && resp.ContentLength > 0 {
		total = have + resp.ContentLength
	}
	f, err := os.OpenFile(part, flags, 0o600)
	if err != nil {
		return &SetupError{Message: "Could not write the model file: " + err.Error(), Err: err}
	}

	var lastData atomic.Int64
	var stalled atomic.Bool
	lastData.Store(time.Now().UnixNano())
	watchDone := make(chan struct{})
	go func() {
		ticker := time.NewTicker(stallCheckInterval)
		defer ticker.Stop()
		for {
			select {
			case <-watchDone:
				return
			case <-ticker.C:
				if time.Since(time.Unix(0, lastData.Load())) > StallTimeout {
					stalled.Store(true)
					cancel()
					return
				}
			}
		}
	}()

	done := have
	var lastReport time.Time
	var readErr, writeErr error
	buf := make([]byte, 256*1024)
	for {
		n, err := resp.Body.Read(buf)
		if n > 0 {
			lastData.Store(time.Now().UnixNano())
			if _, werr := f.Write(buf[:n]); werr != nil {
				writeErr = werr
				break
			}
			done += int64(n)
			if time.Since(lastReport) >= 200*time.Millisecond {
				report(Progress{Done: done, Total: total})
				lastReport = time.Now()
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			readErr = err
			break
		}
	}
	close(watchDone)
	closeErr := f.Close()
	report(Progress{Done: done, Total: total})

	switch {
	case writeErr != nil:
		return &SetupError{Message: "Could not write the model file (is the disk full?): " + writeErr.Error(), Err: writeErr}
	case stalled.Load():
		return &SetupError{Message: "The download stalled: nothing arrived for a while. Check your internet connection, then try again; it will continue where it stopped.", retry: true}
	case readErr != nil && parent.Err() != nil:
		return parent.Err()
	case readErr != nil:
		return networkError(spec.URL, readErr)
	case closeErr != nil:
		return &SetupError{Message: "Could not save the model file: " + closeErr.Error(), Err: closeErr}
	}
	return nil
}

func networkError(rawURL string, err error) error {
	host := "the internet"
	if u, perr := url.Parse(rawURL); perr == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	var dnsErr *net.DNSError
	var netErr net.Error
	switch {
	case errors.As(err, &dnsErr):
		return &SetupError{Message: "Could not reach " + host + ". Check that you are connected to the internet, then try again.", Err: err, retry: true}
	case errors.As(err, &netErr) && netErr.Timeout():
		return &SetupError{Message: "The connection to " + host + " timed out. Check your internet connection, then try again; the download will continue where it stopped.", Err: err, retry: true}
	default:
		return &SetupError{Message: "The download was interrupted (" + err.Error() + "). Check your internet connection, then try again; it will continue where it stopped.", Err: err, retry: true}
	}
}

func contentRangeStart(header string) (int64, bool) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(header), "bytes ")
	if !ok {
		return 0, false
	}
	dash := strings.IndexByte(rest, '-')
	if dash <= 0 {
		return 0, false
	}
	start, err := strconv.ParseInt(rest[:dash], 10, 64)
	if err != nil {
		return 0, false
	}
	return start, true
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return 0
	}
	return info.Size()
}

func fileSHA256(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func FormatBytes(b int64) string {
	switch {
	case b <= 0:
		return "0 B"
	case b >= 1_000_000_000:
		return fmt.Sprintf("%.2f GB", float64(b)/1_000_000_000)
	case b >= 1_000_000:
		return fmt.Sprintf("%.1f MB", float64(b)/1_000_000)
	case b >= 1_000:
		return fmt.Sprintf("%.0f KB", float64(b)/1_000)
	default:
		return fmt.Sprintf("%d B", b)
	}
}
