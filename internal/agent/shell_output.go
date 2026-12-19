package agent

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"sync"
	"unicode/utf8"
)

type boundedOutput struct {
	mu         sync.Mutex
	data       []byte
	breaks     int
	truncated  bool
	partial    bool
	openOutput func() (io.WriteCloser, string, error)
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
	if len(b.data)+len(p) > maxToolBytes || lines > maxToolLines {
		b.truncated = true
		if err := b.preserve(); err != nil {
			return 0, err
		}
	}
	if b.writer != nil {
		if _, b.streamErr = b.writer.Write(p); b.streamErr != nil {
			return 0, b.streamErr
		}
	}
	b.breaks = breaks
	b.data = append(b.data, p...)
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
	b.stream, b.outputPath, b.streamErr = b.openOutput()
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
	}
	return b.streamErr
}

func (b *boundedOutput) OutputPath() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.streamErr != nil || b.stream != nil {
		return ""
	}
	return b.outputPath
}

func (b *boundedOutput) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	data := b.data
	prefix := ""
	if b.truncated {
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
