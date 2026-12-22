package engine

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"
)

// slowServer serves zero-filled files at rate bytes per second on each connection.
type slowServer struct {
	*httptest.Server
	conns, peak, sent atomic.Int64
}

func newSlowServer(b *testing.B, size int64, rate int) *slowServer {
	b.Helper()
	if _, err := exec.LookPath("aria2c"); err != nil {
		b.Skip("aria2c not installed")
	}
	s := &slowServer{}
	s.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := s.conns.Add(1)
		defer s.conns.Add(-1)
		for p := s.peak.Load(); n > p && !s.peak.CompareAndSwap(p, n); p = s.peak.Load() {
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(&slowWriter{w, rate, &s.sent}, r, "", time.Unix(1, 0), io.NewSectionReader(zeros{}, 0, size))
	}))
	b.Cleanup(s.Close)
	return s
}

type zeros struct{}

func (zeros) ReadAt(p []byte, _ int64) (int, error) { clear(p); return len(p), nil }

type slowWriter struct {
	http.ResponseWriter
	rate int
	sent *atomic.Int64
}

func (w *slowWriter) Write(p []byte) (int, error) {
	done := 0
	for done < len(p) {
		n, err := w.ResponseWriter.Write(p[done:min(done+16<<10, len(p))])
		done += n
		w.sent.Add(int64(n))
		if err != nil {
			return done, err
		}
		time.Sleep(time.Duration(n) * time.Second / time.Duration(w.rate))
	}
	return done, nil
}

func batchOf(url string, n int) []BatchItem {
	var items []BatchItem
	for i := range n {
		items = append(items, BatchItem{URL: fmt.Sprintf("%s/%d.bin", url, i), Filename: fmt.Sprintf("%d.bin", i)})
	}
	return items
}

// BenchmarkBatchConnections reports how many connections 20 files open to one server.
func BenchmarkBatchConnections(b *testing.B) {
	s := newSlowServer(b, 8<<20, 1<<20)
	for b.Loop() {
		if _, err := BakeBatchDownload(b.Context(), BatchDownloadOptions{Aria2cBin: "aria2c", Items: batchOf(s.URL, 20), OutputDir: b.TempDir(), Connections: 16}, BakeHandlers{}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(s.peak.Load()), "peak-conns")
}

// BenchmarkBatchSpeedLimit reports the speed of 4 files under a limit of 2 MB/s.
func BenchmarkBatchSpeedLimit(b *testing.B) {
	s := newSlowServer(b, 4<<20, 100<<20)
	for b.Loop() {
		if _, err := BakeBatchDownload(b.Context(), BatchDownloadOptions{Aria2cBin: "aria2c", Items: batchOf(s.URL, 4), OutputDir: b.TempDir(), Connections: 16, SpeedLimit: "2M"}, BakeHandlers{}); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(16*float64(b.N)/b.Elapsed().Seconds(), "MiB/s")
}

// BenchmarkResumeAfterCancel cancels a 32 MiB download half way and reports what the next run fetches.
func BenchmarkResumeAfterCancel(b *testing.B) {
	s := newSlowServer(b, 32<<20, 512<<10)
	var refetched int64
	for b.Loop() {
		opts := DirectDownloadOptions{Aria2cBin: "aria2c", URL: s.URL + "/f.bin", OutputDir: b.TempDir(), Filename: "f.bin", Connections: 16}
		ctx, cancel := context.WithTimeout(b.Context(), 2*time.Second)
		_, err := BakeDirectDownload(ctx, opts, BakeHandlers{})
		cancel()
		if err == nil {
			b.Fatal("the download finished before the cancel")
		}
		before := s.sent.Load()
		if _, err := BakeDirectDownload(b.Context(), opts, BakeHandlers{}); err != nil {
			b.Fatal(err)
		}
		refetched += s.sent.Load() - before
	}
	b.ReportMetric(float64(refetched)/float64(b.N)/(1<<20), "MiB-refetched")
}
