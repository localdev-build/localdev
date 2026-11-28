package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/localdev-build/localdev/internal/project"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// projectWithOutput is projectWithEveryState with what its services wrote:
//   - worker crashed after a progress bar, a coloured error and a Go panic on stderr;
//   - gateway is running and logs requests to stdout only, 600 lines so far;
//   - oneshot wrote to stderr only;
//   - broken has (empty) output files: ldev creates them before it starts a service.
func projectWithOutput() fakeProjectReporter {
	reporter := projectWithEveryState()
	reporter.outputs = map[string]map[project.OutputStream][]string{
		"worker": {
			project.Stdout: {"starting"},
			project.Stderr: {
				"loading 10%\rloading 50%\rloading 100%",
				"\x1b[31mERROR\x1b[0m could not connect to postgres",
				"panic: assignment to entry in nil map",
				"",
				"goroutine 1 [running]:",
				"main.reconcile()",
				"\t/src/worker/main.go:88",
			},
		},
		"gateway": {project.Stdout: numberedLines(600)},
		"oneshot": {project.Stderr: {"migrations done"}},
		"broken":  {},
	}
	return reporter
}

// numberedLines returns "line 1" … "line n".
func numberedLines(n int) []string {
	lines := make([]string, n)
	for i := range lines {
		lines[i] = fmt.Sprintf("line %d", i+1)
	}
	return lines
}

func TestServiceOutput(t *testing.T) {
	tests := []struct {
		name     string
		reporter func() fakeProjectReporter
		input    serviceOutputInput
		want     string
	}{
		{
			name:  "stderr by default, cleaned of terminal escapes",
			input: serviceOutputInput{Service: "worker"},
			want: "worker stderr, 7 lines, the whole output (from /tmp/localdev-test/worker-err.log):\n" +
				"loading 100%\n" +
				"ERROR could not connect to postgres\n" +
				"panic: assignment to entry in nil map\n" +
				"\n" +
				"goroutine 1 [running]:\n" +
				"main.reconcile()\n" +
				"\t/src/worker/main.go:88\n",
		},
		{
			name:  "stdout, one line",
			input: serviceOutputInput{Service: "worker", Stream: "stdout"},
			want:  "worker stdout, 1 line, the whole output (from /tmp/localdev-test/worker-out.log):\nstarting\n",
		},
		{
			name:  "the last lines, with where the rest is",
			input: serviceOutputInput{Service: "worker", Tail: 3},
			want: "worker stderr, last 3 lines (earlier lines not shown; the whole output is in /tmp/localdev-test/worker-err.log):\n" +
				"goroutine 1 [running]:\n" +
				"main.reconcile()\n" +
				"\t/src/worker/main.go:88\n",
		},
		{
			name:  "a service that failed to start: why, instead of its empty files",
			input: serviceOutputInput{Service: "broken"},
			want:  "broken never started, so it has no output: exec: \"./brokn\": no such file or directory\n",
		},
		{
			name: "a service that failed to start, without an error",
			reporter: func() fakeProjectReporter {
				reporter := projectWithOutput()
				reporter.services["broken"] = project.BinaryStatus{State: project.FailedState}
				return reporter
			},
			input: serviceOutputInput{Service: "broken"},
			want:  "broken never started, so it has no output: project_status shows why\n",
		},
		{
			name: "a service without output files",
			reporter: func() fakeProjectReporter {
				reporter := projectWithOutput()
				delete(reporter.outputs, "oneshot")
				return reporter
			},
			input: serviceOutputInput{Service: "oneshot"},
			want:  "oneshot never started, so it has no output; project_status shows why.\n",
		},
		{
			name:  "nothing on stderr: try stdout",
			input: serviceOutputInput{Service: "gateway"},
			want:  "gateway has written nothing to stderr (/tmp/localdev-test/gateway-err.log). Try stream \"stdout\".\n",
		},
		{
			name:  "nothing on stdout: try stderr",
			input: serviceOutputInput{Service: "oneshot", Stream: "stdout"},
			want:  "oneshot has written nothing to stdout (/tmp/localdev-test/oneshot-out.log). Try stream \"stderr\".\n",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reporter := projectWithOutput()
			if test.reporter != nil {
				reporter = test.reporter()
			}
			server := newTestServer(reporter)

			result, _, err := server.serviceOutput(context.Background(), nil, test.input)
			require.NoError(t, err)
			assert.Equal(t, test.want, resultText(t, result))
		})
	}
}

// TestServiceOutputLineLimits checks how many lines come back: 50 unless asked, never more than 500.
func TestServiceOutputLineLimits(t *testing.T) {
	tests := []struct {
		name      string
		tail      int
		wantLines int
	}{
		{"the default", 0, 50},
		{"one line", 1, 1},
		{"as asked", 120, 120},
		{"the maximum", 500, 500},
		{"capped at the maximum", 5000, 500},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			server := newTestServer(projectWithOutput())

			result, _, err := server.serviceOutput(context.Background(), nil,
				serviceOutputInput{Service: "gateway", Stream: "stdout", Tail: test.tail})
			require.NoError(t, err)

			// gateway wrote 600 lines, so every answer is the newest lines, and says there are more.
			lines := strings.Split(strings.TrimSuffix(resultText(t, result), "\n"), "\n")
			header, body := lines[0], lines[1:]
			assert.Contains(t, header, fmt.Sprintf("last %s (earlier lines not shown;", countOf(test.wantLines, "line")))
			require.Len(t, body, test.wantLines)
			assert.Equal(t, fmt.Sprintf("line %d", 600-test.wantLines+1), body[0])
			assert.Equal(t, "line 600", body[len(body)-1])
		})
	}
}

func TestServiceOutputErrors(t *testing.T) {
	tests := []struct {
		name      string
		reporter  func() fakeProjectReporter
		input     serviceOutputInput
		wantError string
	}{
		{
			name:      "an unknown service: the error lists the services, sorted",
			input:     serviceOutputInput{Service: "wroker"},
			wantError: `no service named "wroker"; services are: broken, gateway, oneshot, worker`,
		},
		{
			name:      "an unknown stream",
			input:     serviceOutputInput{Service: "worker", Stream: "both"},
			wantError: `invalid stream "both": use "stderr" or "stdout"`,
		},
		{
			name:      "streams are lowercase",
			input:     serviceOutputInput{Service: "worker", Stream: "STDERR"},
			wantError: `invalid stream "STDERR": use "stderr" or "stdout"`,
		},
		{
			name:      "a negative tail",
			input:     serviceOutputInput{Service: "worker", Tail: -1},
			wantError: "invalid tail -1: use a number of lines between 1 and 500",
		},
		{
			name: "the output can't be read",
			reporter: func() fakeProjectReporter {
				reporter := projectWithOutput()
				reporter.outputErr = &os.PathError{Op: "open", Path: "/tmp/localdev-test/worker-err.log", Err: os.ErrPermission}
				return reporter
			},
			input:     serviceOutputInput{Service: "worker"},
			wantError: "could not read the stderr of worker: open /tmp/localdev-test/worker-err.log: permission denied",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			reporter := projectWithOutput()
			if test.reporter != nil {
				reporter = test.reporter()
			}
			server := newTestServer(reporter)

			result, _, err := server.serviceOutput(context.Background(), nil, test.input)
			assert.Nil(t, result)
			assert.EqualError(t, err, test.wantError)
		})
	}
}

func TestServiceOutputKeepsTheReadErrorForErrorsIs(t *testing.T) {
	reporter := projectWithOutput()
	reporter.outputErr = &os.PathError{Op: "open", Path: "/tmp/localdev-test/worker-err.log", Err: os.ErrPermission}
	server := newTestServer(reporter)

	_, _, err := server.serviceOutput(context.Background(), nil, serviceOutputInput{Service: "worker"})
	assert.True(t, errors.Is(err, os.ErrPermission), "got %v", err)
}

// TestServiceOutputOverMCP calls the tool the way an agent does. Errors come back as tool results
// with isError set, which the model reads, rather than as failed requests.
func TestServiceOutputOverMCP(t *testing.T) {
	ctx := context.Background()
	server := newTestServer(projectWithOutput())
	session := connectTestClient(t, server)

	t.Run("output", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
			Name:      "service_output",
			Arguments: map[string]any{"service": "worker", "tail": 3},
		})
		require.NoError(t, err)
		assert.False(t, result.IsError)
		assert.Equal(t, "worker stderr, last 3 lines (earlier lines not shown; the whole output is in /tmp/localdev-test/worker-err.log):\n"+
			"goroutine 1 [running]:\nmain.reconcile()\n\t/src/worker/main.go:88\n", resultText(t, result))
	})

	t.Run("an unknown service is a tool error the model can act on", func(t *testing.T) {
		result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{
			Name:      "service_output",
			Arguments: map[string]any{"service": "wroker"},
		})
		require.NoError(t, err)
		assert.True(t, result.IsError)
		assert.Equal(t, `no service named "wroker"; services are: broken, gateway, oneshot, worker`, resultText(t, result))
	})

	// The SDK checks the arguments against the schema built from serviceOutputInput, before the
	// handler runs.
	invalidArguments := []struct {
		name      string
		arguments map[string]any
	}{
		{"no service", map[string]any{}},
		{"tail isn't a number", map[string]any{"service": "worker", "tail": "ten"}},
		{"an unknown argument", map[string]any{"service": "worker", "lines": 10}},
	}
	for _, test := range invalidArguments {
		t.Run(test.name, func(t *testing.T) {
			result, err := session.CallTool(ctx, &mcpsdk.CallToolParams{Name: "service_output", Arguments: test.arguments})
			require.NoError(t, err)
			assert.True(t, result.IsError, "the call should fail: %s", resultText(t, result))
		})
	}
}

func TestCleanTerminalLine(t *testing.T) {
	tests := []struct {
		name string
		line string
		want string
	}{
		{"plain text stays", "listening on :8080", "listening on :8080"},
		{"brackets and percent signs stay", "[worker] 50% done", "[worker] 50% done"},
		{"tabs stay", "\t/src/worker/main.go:88", "\t/src/worker/main.go:88"},
		{"an empty line", "", ""},
		{"a colour", "\x1b[31mERROR\x1b[0m connection refused", "ERROR connection refused"},
		{"bold and colour", "\x1b[1;33mWARN\x1b[22;39m slow query", "WARN slow query"},
		{"cursor movement", "\x1b[2K\x1b[1Gprogress 42%", "progress 42%"},
		{"a hyperlink", "see \x1b]8;;https://localdev.build\x07the docs\x1b]8;;\x07", "see the docs"},
		{"a window title ended by ESC \\", "\x1b]0;ldev\x1b\\ready", "ready"},
		{"a progress bar: what was shown last", "10%\r50%\r100%", "100%"},
		{"a coloured progress bar", "\x1b[32m10%\x1b[0m\r\x1b[32m100%\x1b[0m", "100%"},
		{"a carriage return at the end overwrites nothing", "done\r", "done"},
		{"a progress bar that ends with a carriage return", "10%\r100%\r", "100%"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, cleanTerminalLine(test.line))
		})
	}
}
