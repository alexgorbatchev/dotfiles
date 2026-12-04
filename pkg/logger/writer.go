package logger

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"time"
)

// LineWriter wraps a Logger and buffer to process output line-by-line.
// It is thread-safe for concurrent writes (e.g. stdout and stderr from exec.Cmd).
type LineWriter struct {
	mu           sync.Mutex
	logger       *Logger
	prefix       string
	buf          bytes.Buffer
	written      bool
	partialDelay time.Duration
	partialTimer *time.Timer
}

// NewLineWriter creates a new LineWriter wrapping the provided Logger and line prefix.
func NewLineWriter(log *Logger, prefix string) *LineWriter {
	return &LineWriter{
		logger: log,
		prefix: prefix,
	}
}

// NewPromptWriter logs complete lines immediately and releases partial lines
// after a brief pause, so commands can display prompts before reading input.
func NewPromptWriter(log *Logger, prefix string) *LineWriter {
	writer := NewLineWriter(log, prefix)
	writer.partialDelay = 100 * time.Millisecond
	return writer
}

// HasWritten reports whether any output lines have been written through this LineWriter.
func (l *LineWriter) HasWritten() bool {
	if l == nil {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.written
}

// Reset clears the buffer and resets the written state for a new command execution.
func (l *LineWriter) Reset() {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopPartialTimer()
	l.buf.Reset()
	l.written = false
}

func (l *LineWriter) Write(p []byte) (int, error) {
	if l == nil || l.logger == nil {
		return len(p), nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	l.stopPartialTimer()
	l.buf.Write(p)
	for {
		line, err := l.buf.ReadString('\n')
		if err != nil {
			l.buf.Write([]byte(line))
			break
		}
		trimmed := strings.TrimSuffix(line, "\n")
		trimmed = strings.TrimSuffix(trimmed, "\r")
		l.written = true
		l.logger.Info(Message(fmt.Sprintf("%s %s", l.prefix, trimmed)))
	}
	if l.partialDelay > 0 && l.buf.Len() > 0 {
		var timer *time.Timer
		timer = time.AfterFunc(l.partialDelay, func() {
			l.mu.Lock()
			defer l.mu.Unlock()
			if l.partialTimer == timer {
				l.partialTimer = nil
				l.flushLocked()
			}
		})
		l.partialTimer = timer
	}
	return len(p), nil
}

func (l *LineWriter) Flush() {
	if l == nil || l.logger == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	l.stopPartialTimer()
	l.flushLocked()
}

func (l *LineWriter) stopPartialTimer() {
	if l.partialTimer != nil {
		l.partialTimer.Stop()
		l.partialTimer = nil
	}
}

func (l *LineWriter) flushLocked() {
	if l.buf.Len() > 0 {
		trimmed := strings.TrimSuffix(l.buf.String(), "\r")
		if trimmed != "" {
			l.written = true
			l.logger.Info(Message(fmt.Sprintf("%s %s", l.prefix, trimmed)))
		}
		l.buf.Reset()
	}
}

// PrintError prints the error formatted with the line prefix if no lines were written yet.
func (l *LineWriter) PrintError(err error) {
	if l == nil || l.logger == nil || err == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	l.stopPartialTimer()
	l.flushLocked()

	if !l.written {
		l.written = true
		l.logger.Info(Message(fmt.Sprintf("%s %v", l.prefix, err)))
	}
}
