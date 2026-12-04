package logger

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestParseLogLevel(t *testing.T) {
	tests := []struct {
		input   string
		want    LogLevel
		wantErr bool
	}{
		{"verbose", LogLevelVerbose, false},
		{"DEFAULT", LogLevelDefault, false},
		{" quiet ", LogLevelQuiet, false},
		{"invalid", LogLevelDefault, true},
	}
	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			got, err := ParseLogLevel(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseLogLevel(%q) error = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Fatalf("ParseLogLevel(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}

func TestGetLogLevelFromFlags(t *testing.T) {
	tests := []struct {
		name    string
		log     string
		quiet   bool
		verbose bool
		want    LogLevel
		wantErr bool
	}{
		{"quiet flag wins", "verbose", true, false, LogLevelQuiet, false},
		{"verbose flag wins", "quiet", false, true, LogLevelVerbose, false},
		{"quiet over verbose", "default", true, true, LogLevelQuiet, false},
		{"parse log flag", "verbose", false, false, LogLevelVerbose, false},
		{"default log flag", "default", false, false, LogLevelDefault, false},
		{"invalid log flag", "invalid", false, false, LogLevelDefault, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := GetLogLevelFromFlags(tt.log, tt.quiet, tt.verbose)
			if (err != nil) != tt.wantErr {
				t.Fatalf("GetLogLevelFromFlags() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Fatalf("GetLogLevelFromFlags() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLoggerOutputAndLevels(t *testing.T) {
	var buf bytes.Buffer
	l := New(Config{
		Level:  LogLevelDefault,
		Writer: &buf,
	})

	l.Debug("should not print")
	l.Info("hello info")
	l.Warn("hello warn")
	l.Error("hello error")

	output := buf.String()
	if strings.Contains(output, "should not print") {
		t.Errorf("Debug log printed but level is DEFAULT: %q", output)
	}
	if !strings.Contains(output, "INFO\thello info\n") {
		t.Errorf("Expected INFO block, got: %q", output)
	}
	if !strings.Contains(output, "WARN\thello warn\n") {
		t.Errorf("Expected WARN block, got: %q", output)
	}
	if !strings.Contains(output, "ERROR\thello error\n") {
		t.Errorf("Expected ERROR block, got: %q", output)
	}
}

func TestLoggerAgentModeNoColor(t *testing.T) {
	t.Setenv("AGENT", "1")
	var buf bytes.Buffer
	l := New(Config{
		Level:  LogLevelDefault,
		Writer: &buf,
	})

	l.Info("agent message")
	out := buf.String()
	if strings.Contains(out, "\033[") {
		t.Errorf("expected no ANSI color sequences when AGENT=1, got: %q", out)
	}
	if !strings.Contains(out, "INFO\tagent message\n") {
		t.Errorf("expected clean INFO tag when AGENT=1, got: %q", out)
	}
}

func TestLoggerTraceModeCaller(t *testing.T) {
	var buf bytes.Buffer
	l := New(Config{
		Level:  LogLevelVerbose,
		Trace:  true,
		Writer: &buf,
	})

	l.Info("hello trace")

	output := buf.String()
	// Should contain "pkg/logger/logger_test.go" and " - hello trace"
	if !strings.Contains(output, "pkg/logger/logger_test.go:") {
		t.Errorf("Expected caller location info in trace mode, got: %q", output)
	}
	if !strings.Contains(output, " - hello trace\n") {
		t.Errorf("Expected separator ' - hello trace' in trace mode, got: %q", output)
	}
}

func TestLoggerContextAndSubLoggers(t *testing.T) {
	var buf bytes.Buffer
	parent := New(Config{
		Level:  LogLevelDefault,
		Writer: &buf,
	})

	sub := parent.WithTag("tool-abc")
	sub.Info("running child")

	output := buf.String()
	if !strings.Contains(output, "INFO\t[tool-abc] running child\n") {
		t.Errorf("Expected context prefix, got: %q", output)
	}

	// Chaining WithTag replaces existing tag (enforcing single-tag rule)
	sub2 := sub.WithTag("sub-tag")
	buf.Reset()
	sub2.Info("running sub-tagged")
	output = buf.String()
	if !strings.Contains(output, "INFO\t[sub-tag] running sub-tagged\n") {
		t.Errorf("Expected single replaced context prefix, got: %q", output)
	}
	if strings.Contains(output, "[tool-abc]") {
		t.Errorf("Expected [tool-abc] to be replaced, got: %q", output)
	}

	// Overwrite/SetPrefix
	sub.SetPrefix("new-prefix")
	buf.Reset()
	sub.Info("running with new prefix")
	output = buf.String()
	if !strings.Contains(output, "INFO\t[new-prefix] running with new prefix\n") {
		t.Errorf("Expected set prefix, got: %q", output)
	}

	// Empty SetPrefix clears contexts
	sub.SetPrefix("")
	buf.Reset()
	sub.Info("running without prefix")
	output = buf.String()
	if strings.Contains(output, "[") || strings.Contains(output, "]") {
		t.Errorf("Expected no prefix after SetPrefix(\"\"), got: %q", output)
	}
}

func TestErrorFilteringNonTraceMode(t *testing.T) {
	var buf bytes.Buffer
	l := New(Config{
		Level:  LogLevelDefault,
		Writer: &buf,
	})

	// Error with .tool.ts stack frame
	errWithTool := errors.New("something went wrong\n  at hook (flux.tool.ts:14)\n  at other (/path/to/some/file.ts:2)")
	l.Error("execution failed", errWithTool)

	output := buf.String()
	if !strings.Contains(output, "ERROR\texecution failed\t(flux.tool.ts:14)\n") {
		t.Errorf("Expected tool error formatting, got: %q", output)
	}

	// Error without .tool.ts stack frame (purely internal) - should be dropped
	errInternal := errors.New("internal database error\n  at query (/path/to/db.go:20)")
	buf.Reset()
	l.Error("database query failed", errInternal)
	output = buf.String()
	if strings.Contains(output, "internal database error") || strings.Contains(output, "db.go") {
		t.Errorf("Expected internal error detail to be dropped, got: %q", output)
	}
	if !strings.Contains(output, "ERROR\tdatabase query failed\n") {
		t.Errorf("Expected basic error message to be printed, got: %q", output)
	}
}

func TestErrorFilteringTraceMode(t *testing.T) {
	var buf bytes.Buffer
	l := New(Config{
		Level:  LogLevelVerbose,
		Trace:  true,
		Writer: &buf,
	})

	errWithTool := errors.New("something went wrong\n  at hook (flux.tool.ts:14)")
	l.Error("execution failed", errWithTool)

	output := buf.String()
	// In trace mode, error object should pass through and be printed fully
	if !strings.Contains(output, "something went wrong") {
		t.Errorf("Expected full error string in trace mode, got: %q", output)
	}
}

func TestLoggerFatal(t *testing.T) {
	var buf bytes.Buffer
	l := New(Config{
		Level:  LogLevelDefault,
		Writer: &buf,
	})

	fatalCalled := false
	l.onFatal = func() {
		fatalCalled = true
	}

	l.Fatal("system failure")

	if !fatalCalled {
		t.Errorf("Expected fatal exit callback to be invoked")
	}
	output := buf.String()
	if !strings.Contains(output, "FATAL\tsystem failure\n") {
		t.Errorf("Expected FATAL log line, got: %q", output)
	}
}

func TestExtractToolFileLocations(t *testing.T) {
	tests := []struct {
		name   string
		errStr string
		want   []string
	}{
		{
			"single match",
			"Error: failed\n  at hook (/path/to/flux.tool.ts:14:13)",
			[]string{"flux.tool.ts:14"},
		},
		{
			"multiple matches",
			"Error: failed\n  at hook (/path/to/flux.tool.ts:14:13)\n  at second (other.tool.js:20)",
			[]string{"flux.tool.ts:14", "other.tool.js:20"},
		},
		{
			"no matches",
			"Error: failed\n  at internal (/path/to/db.go:40)",
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ExtractToolFileLocations(tt.errStr)
			if len(got) == 0 && len(tt.want) == 0 {
				return
			}
			// check equivalence
			if fmt.Sprintf("%v", got) != fmt.Sprintf("%v", tt.want) {
				t.Errorf("ExtractToolFileLocations() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCoverageFillers(t *testing.T) {
	// Test Message.String()
	msg := Message("test-message")
	if msg.String() != "test-message" {
		t.Errorf("Message.String() = %q, want %q", msg.String(), "test-message")
	}

	var buf bytes.Buffer
	l := New(Config{
		Level:  LogLevelVerbose,
		Writer: &buf,
	})

	// Test Trace log
	l.Trace("hello trace")
	output := buf.String()
	if !strings.Contains(output, "TRACE\thello trace\n") {
		t.Errorf("Expected TRACE log, got: %q", output)
	}

	// Test handler WithAttrs/WithGroup boilerplate
	h := l.slog.Handler()
	if h.WithAttrs(nil) != h {
		t.Errorf("WithAttrs did not return the handler")
	}
	if h.WithGroup("") != h {
		t.Errorf("WithGroup did not return the handler")
	}

	// Test cleanCallerPath directly
	paths := []struct {
		input string
		want  string
	}{
		{"/home/user/workspace/pkg/fs/mem_fs.go", "pkg/fs/mem_fs.go"},
		{"/home/user/workspace/cmd/dotfiles/main.go", "cmd/dotfiles/main.go"},
		{"/home/user/main.go", "main.go"},
	}
	for _, p := range paths {
		if got := cleanCallerPath(p.input); got != p.want {
			t.Errorf("cleanCallerPath(%q) = %q, want %q", p.input, got, p.want)
		}
	}

	// 1. Test NewTabHandler and New with nil writer
	handlerNilWriter := NewTabHandler(nil, false, LevelInfo)
	if handlerNilWriter.writer == nil {
		t.Errorf("Expected NewTabHandler with nil to fall back to a writer")
	}

	loggerNilWriter := New(Config{Writer: nil})
	if loggerNilWriter.writer == nil {
		t.Errorf("Expected New with nil writer to fall back to a writer")
	}

	// 2. Test quiet log level mapping
	loggerQuiet := New(Config{Level: LogLevelQuiet, Writer: &buf})
	if loggerQuiet.level != LogLevelQuiet {
		t.Errorf("Expected quiet level to be configured")
	}

	// 3. Test non-error arguments in non-trace mode
	loggerDefault := New(Config{Level: LogLevelDefault, Writer: &buf})
	buf.Reset()
	loggerDefault.Info("message with string arg", "hello")
	output = buf.String()
	if !strings.Contains(output, "INFO\tmessage with string arg\thello\n") {
		t.Errorf("Expected non-error arguments to pass through in non-trace mode, got %q", output)
	}

	// 4. Test FormatErrorForUser with nil error
	if got := FormatErrorForUser(nil); got != "" {
		t.Errorf("FormatErrorForUser(nil) = %q, want empty string", got)
	}
}

func TestLoggerGettersAndWithTag(t *testing.T) {
	var buf bytes.Buffer
	l := New(Config{
		Level:  LogLevelVerbose,
		Trace:  true,
		Writer: &buf,
	})

	if l.Level() != LogLevelVerbose {
		t.Errorf("Level() = %v, want %v", l.Level(), LogLevelVerbose)
	}
	if l.TraceMode() != true {
		t.Errorf("TraceMode() = false, want true")
	}
	if !l.IsDebug() {
		t.Errorf("IsDebug() = false, want true for verbose logger")
	}
	defaultLogger := New(Config{Level: LogLevelDefault, Writer: &buf})
	if defaultLogger.IsDebug() {
		t.Errorf("IsDebug() = true, want false for default logger")
	}
	if l.Writer() != &buf {
		t.Errorf("Writer() mismatch")
	}

	tagged := l.WithTag("child")
	if len(tagged.tags) != 1 || tagged.tags[0] != "child" {
		t.Errorf("WithTag tags = %v, want [child]", tagged.tags)
	}

	replaced := tagged.WithTag("replacement")
	if len(replaced.tags) != 1 || replaced.tags[0] != "replacement" {
		t.Errorf("WithTag replaced tags = %v, want [replacement]", replaced.tags)
	}

	// Nil receiver checks
	var nilLogger *Logger
	if nilLogger.WithTag("tag") != nil {
		t.Errorf("nilLogger.WithTag() should return nil")
	}
	if nilLogger.Level() != LogLevelDefault {
		t.Errorf("nilLogger.Level() should default to LogLevelDefault")
	}
	if nilLogger.TraceMode() != false {
		t.Errorf("nilLogger.TraceMode() should return false")
	}
	if nilLogger.IsDebug() != false {
		t.Errorf("nilLogger.IsDebug() should return false")
	}
	if nilLogger.Writer() == nil {
		t.Errorf("nilLogger.Writer() should default to os.Stderr, got nil")
	}
	if nilLogger.SetPrefix("tag") != nil {
		t.Errorf("nilLogger.SetPrefix() should return nil")
	}

	// Nil writer check on Writer()
	lNil := &Logger{}
	if lNil.Writer() == nil {
		t.Errorf("lNil.Writer() should default to os.Stderr, got nil")
	}
}

func TestTabHandler_ColorSupport(t *testing.T) {
	t.Run("no color on buffer writer", func(t *testing.T) {
		var buf bytes.Buffer
		h := NewTabHandler(&buf, false, LevelInfo)
		r := slog.NewRecord(time.Now(), LevelInfo, "test info", 0)
		if err := h.Handle(context.Background(), r); err != nil {
			t.Fatalf("Handle error: %v", err)
		}
		if !strings.HasPrefix(buf.String(), "INFO\ttest info\n") {
			t.Errorf("expected plain INFO on non-terminal writer, got: %q", buf.String())
		}
	})

	t.Run("isColorSupported returns false when NO_COLOR is set", func(t *testing.T) {
		t.Setenv("NO_COLOR", "1")
		if isColorSupported(os.Stderr) {
			t.Errorf("expected isColorSupported = false when NO_COLOR is set")
		}
	})

	t.Run("isColorSupported returns false when TERM=dumb", func(t *testing.T) {
		t.Setenv("TERM", "dumb")
		if isColorSupported(os.Stderr) {
			t.Errorf("expected isColorSupported = false when TERM=dumb")
		}
	})
}

func TestLogger_ConcurrentTaggedLoggers(t *testing.T) {
	var buf bytes.Buffer
	l := New(Config{
		Level:  LogLevelDefault,
		Writer: &buf,
	})

	const numWorkers = 10
	const messagesPerWorker = 50
	var wg sync.WaitGroup
	wg.Add(numWorkers)

	for i := 0; i < numWorkers; i++ {
		go func(workerID int) {
			defer wg.Done()
			tagged := l.WithTag(fmt.Sprintf("worker-%d", workerID))
			for m := 0; m < messagesPerWorker; m++ {
				tagged.Info(Message(fmt.Sprintf("message %d from worker %d", m, workerID)))
			}
		}(i)
	}

	wg.Wait()

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	expectedLines := numWorkers * messagesPerWorker
	if len(lines) != expectedLines {
		t.Fatalf("expected %d log lines, got %d", expectedLines, len(lines))
	}

	for i, line := range lines {
		if !strings.HasPrefix(line, "INFO\t") {
			t.Errorf("line %d does not start with INFO\\t: %q", i, line)
		}
		if !strings.Contains(line, "[worker-") {
			t.Errorf("line %d missing worker tag: %q", i, line)
		}
	}
}

func TestTabHandler_MutexSharing(t *testing.T) {
	var buf bytes.Buffer
	l := New(Config{Writer: &buf})
	th, ok := l.slog.Handler().(*TabHandler)
	if !ok {
		t.Fatalf("expected *TabHandler, got %T", l.slog.Handler())
	}
	if th.mu == nil {
		t.Fatalf("expected th.mu to be initialized")
	}

	hAttrs, ok := th.WithAttrs(nil).(*TabHandler)
	if !ok || hAttrs.mu != th.mu {
		t.Errorf("WithAttrs did not preserve mu pointer")
	}

	hGroup, ok := th.WithGroup("group").(*TabHandler)
	if !ok || hGroup.mu != th.mu {
		t.Errorf("WithGroup did not preserve mu pointer")
	}

	sub := l.WithTag("child")
	subHandler, ok := sub.slog.Handler().(*TabHandler)
	if !ok || subHandler.mu != th.mu {
		t.Errorf("WithTag did not preserve mu pointer")
	}
}

func TestPromptWriterFlushesPartialLinesWhileCommandRuns(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var output bytes.Buffer
		writer := NewPromptWriter(New(Config{Writer: &output}), "|")
		_, _ = io.WriteString(writer, "Ready")
		_, _ = io.WriteString(writer, " for input\n")
		if !strings.Contains(output.String(), "| Ready for input\n") {
			t.Fatalf("unexpected output before the pause: %q", output.String())
		}

		_, _ = io.WriteString(writer, "Proceed? ")
		time.Sleep(time.Second)
		synctest.Wait()
		if !strings.Contains(output.String(), "| Proceed? ") {
			t.Fatalf("prompt was still buffered: %q", output.String())
		}
		writer.Flush()
		if strings.Count(output.String(), "| Proceed? ") != 1 {
			t.Fatalf("expected one prompt after the pause: %q", output.String())
		}
	})
}
