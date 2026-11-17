package project

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func writeFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.log")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func TestTailLines(t *testing.T) {
	tests := []struct {
		name          string
		content       string
		n             int
		want          []string
		wantTruncated bool
	}{
		{"last lines", "a\nb\nc\nd\n", 2, []string{"c", "d"}, true},
		{"fewer lines than asked", "a\nb\n", 10, []string{"a", "b"}, false},
		{"exactly n lines", "a\nb\n", 2, []string{"a", "b"}, false},
		{"no final newline", "a\nb\nc", 2, []string{"b", "c"}, true},
		{"CRLF", "a\r\nb\r\n", 5, []string{"a", "b"}, false},
		{"blank lines kept", "a\n\nb\n", 5, []string{"a", "", "b"}, false},
		{"empty file", "", 5, nil, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			lines, truncated, err := tailLines(writeFile(t, tt.content), tt.n)
			require.NoError(t, err)
			assert.Equal(t, tt.want, lines)
			assert.Equal(t, tt.wantTruncated, truncated)
		})
	}
}

func TestTailLinesOfALargeFile(t *testing.T) {
	var b strings.Builder
	for i := range 100_000 { // ~1.5 MB: many read blocks
		fmt.Fprintf(&b, "line %06d\n", i)
	}
	lines, truncated, err := tailLines(writeFile(t, b.String()), 3)
	require.NoError(t, err)
	assert.Equal(t, []string{"line 099997", "line 099998", "line 099999"}, lines)
	assert.True(t, truncated)
}

func TestTailLinesCutsLongLines(t *testing.T) {
	long := strings.Repeat("é", maxOutputLineBytes) // 2 bytes per character: cut mid-character
	lines, _, err := tailLines(writeFile(t, "short\n"+long+"\n"), 5)
	require.NoError(t, err)
	require.Len(t, lines, 2)
	assert.Equal(t, "short", lines[0])
	assert.LessOrEqual(t, len(lines[1]), maxOutputLineBytes+40)
	assert.True(t, strings.HasSuffix(lines[1], fmt.Sprintf("… [%d more bytes]", maxOutputLineBytes)))
	assert.NotContains(t, lines[1], "�", "no broken character")
}

func TestTailLinesStopsAtTheReadCap(t *testing.T) {
	// One line with no line break, longer than what is read: its end comes back, cut.
	lines, truncated, err := tailLines(writeFile(t, strings.Repeat("x", maxOutputReadBytes+outputReadBlock)), 5)
	require.NoError(t, err)
	require.Len(t, lines, 1)
	assert.True(t, truncated)
	assert.Contains(t, lines[0], "more bytes]")
}

func TestServiceOutput(t *testing.T) {
	dir := t.TempDir()
	stdout, stderr := filepath.Join(dir, "api-out.log"), filepath.Join(dir, "api-err.log")
	require.NoError(t, os.WriteFile(stdout, []byte("listening on :8080\n"), 0o600))
	require.NoError(t, os.WriteFile(stderr, []byte("panic: boom\n\ngoroutine 1 [running]:\nmain.main()\n"), 0o600))
	c := &Curator{project: map[string]*Service{
		"api":    {name: "api", stdoutPath: stdout, stderrPath: stderr},
		"broken": {name: "broken"}, // failed before its output files existed
	}}

	out, err := c.ServiceOutput("api", Stderr, 3)
	require.NoError(t, err)
	assert.Equal(t, stderr, out.Path)
	assert.Equal(t, []string{"", "goroutine 1 [running]:", "main.main()"}, out.Lines)
	assert.True(t, out.Truncated)

	out, err = c.ServiceOutput("api", Stdout, 10)
	require.NoError(t, err)
	assert.Equal(t, []string{"listening on :8080"}, out.Lines)

	out, err = c.ServiceOutput("broken", Stderr, 10)
	require.NoError(t, err)
	assert.Empty(t, out.Lines)
	assert.Empty(t, out.Path)

	_, err = c.ServiceOutput("nope", Stderr, 10)
	assert.ErrorIs(t, err, ErrUnknownService)
}
