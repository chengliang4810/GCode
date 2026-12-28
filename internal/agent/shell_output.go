package agent

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type boundedOutput struct {
	ctx        context.Context
	preview    sync.Mutex
	savedPath  string
	lastWrite  time.Time
	mu         sync.Mutex
	data       []byte
	breaks     int
	truncated  bool
	keepFirst  bool
	partial    bool
	openOutput func(context.Context) (io.WriteCloser, string, error)
	stream     io.WriteCloser
	writer     *bufio.Writer
	outputPath string
	streamErr  error
}

func (b *boundedOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.streamErr != nil {
		return 0, b.streamErr
	}
	if len(p) == 0 {
		return 0, nil
	}
	breaks := b.breaks + bytes.Count(p, []byte{'\n'})
	lines := breaks
	if p[len(p)-1] != '\n' {
		lines++
	}
	truncated := len(b.data)+len(p) > maxToolBytes || lines > maxToolLines
	if truncated {
		if err := b.preserve(); err != nil {
			return 0, err
		}
	}
	if b.writer != nil {
		if _, b.streamErr = b.writer.Write(p); b.streamErr != nil {
			return 0, b.streamErr
		}
	}
	// A storage wait must not block task snapshots or cancellation.
	b.preview.Lock()
	defer b.preview.Unlock()
	b.lastWrite = time.Now()
	if b.keepFirst && b.truncated {
		return len(p), nil
	}
	b.truncated = b.truncated || truncated
	b.breaks = breaks
	b.data = append(b.data, p...)
	if b.keepFirst && truncated {
		b.data = b.data[:min(len(b.data), maxToolBytes)]
		end := 0
		for range maxToolLines {
			i := bytes.IndexByte(b.data[end:], '\n')
			if i < 0 {
				break
			}
			end += i + 1
		}
		if end > 0 {
			b.data = b.data[:end]
		}
		return len(p), nil
	}
	if excess := len(b.data) - maxToolBytes; excess > 0 {
		b.partial = b.data[excess-1] != '\n'
		b.breaks -= bytes.Count(b.data[:excess], []byte{'\n'})
		b.data = b.data[excess:]
	}
	limit := maxToolLines
	if p[len(p)-1] != '\n' {
		limit--
	}
	for b.breaks > limit {
		b.data = b.data[bytes.IndexByte(b.data, '\n')+1:]
		b.breaks--
		b.partial = false
	}
	return len(p), nil
}

func (b *boundedOutput) preserve() error {
	if b.openOutput == nil || b.stream != nil {
		return b.streamErr
	}
	b.stream, b.outputPath, b.streamErr = b.openOutput(b.ctx)
	if b.streamErr != nil {
		return b.streamErr
	}
	if b.stream == nil || b.outputPath == "" {
		b.streamErr = errors.New("output storage returned no stream or path")
		return b.streamErr
	}
	b.writer = bufio.NewWriterSize(b.stream, 32<<10)
	_, b.streamErr = b.writer.Write(b.data)
	return b.streamErr
}

func (b *boundedOutput) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.writer != nil {
		b.streamErr = errors.Join(b.streamErr, b.writer.Flush())
		b.writer = nil
	}
	if b.stream != nil {
		b.streamErr = errors.Join(b.streamErr, b.stream.Close())
		b.stream = nil
		if b.streamErr == nil {
			b.preview.Lock()
			b.savedPath = b.outputPath
			b.preview.Unlock()
		}
	}
	return b.streamErr
}

func (b *boundedOutput) OutputPath() string {
	b.preview.Lock()
	defer b.preview.Unlock()
	return b.savedPath
}

func (b *boundedOutput) String() string {
	b.preview.Lock()
	defer b.preview.Unlock()
	data := b.data
	prefix := ""
	if b.truncated {
		if b.keepFirst {
			return strings.ToValidUTF8(string(data), "\uFFFD") + "[Further output omitted]"
		}
		prefix = "[Earlier output omitted]\n"
		if i := bytes.IndexByte(data, '\n'); b.partial && i >= 0 && len(bytes.TrimSpace(data[i+1:])) > 0 {
			data = data[i+1:]
		}
		for len(data) > 0 && !utf8.RuneStart(data[0]) {
			data = data[1:]
		}
	}
	return prefix + strings.ToValidUTF8(string(data), "\uFFFD")
}
