package project

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// OutputStream is a service's standard output or standard error.
type OutputStream string

const (
	Stdout OutputStream = "stdout"
	Stderr OutputStream = "stderr"
)

// ErrUnknownService is returned for a service the Projectfile doesn't define.
var ErrUnknownService = errors.New("unknown service")

// ServiceOutput is the end of what a service wrote to stdout or stderr.
type ServiceOutput struct {
	Service string
	Stream  OutputStream
	// Path is the file holding the whole output; empty if the service failed before it was created.
	Path string
	// Lines are the last lines, oldest first.
	Lines []string
	// Truncated is set when the output has more lines before Lines.
	Truncated bool
}

// Limits on what a tail returns, so one call can't return a log file of gigabytes.
const (
	// maxOutputLineBytes cuts single lines (a minified bundle, a dumped JSON) to this length.
	maxOutputLineBytes = 4096
	// maxOutputReadBytes bounds how much of the end of the file is read to find the lines.
	maxOutputReadBytes = 4 << 20
	outputReadBlock    = 64 << 10
)

// ServiceOutput returns the last lines (at most maxLines) that the service wrote to stream.
func (c *Curator) ServiceOutput(name string, stream OutputStream, maxLines int) (ServiceOutput, error) {
	c.mu.RLock()
	service, ok := c.project[name]
	c.mu.RUnlock()
	if !ok {
		return ServiceOutput{}, fmt.Errorf("%w %q", ErrUnknownService, name)
	}

	output := ServiceOutput{Service: name, Stream: stream, Path: service.stdoutPath}
	if stream == Stderr {
		output.Path = service.stderrPath
	}
	if output.Path == "" {
		return output, nil
	}
	lines, truncated, err := tailLines(output.Path, maxLines)
	if errors.Is(err, os.ErrNotExist) {
		return output, nil
	}
	if err != nil {
		return ServiceOutput{}, err
	}
	output.Lines, output.Truncated = lines, truncated
	return output, nil
}

// tailLines returns the last n lines of the file at path, oldest first, reading backwards from
// the end in blocks so that a large file isn't read whole. Lines longer than maxOutputLineBytes
// are cut. truncated is set when the file has more before the returned lines.
func tailLines(path string, n int) (lines []string, truncated bool, err error) {
	if n <= 0 {
		return nil, false, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, false, err
	}

	// Read blocks from the end until the buffer holds n complete lines (n+1 line breaks, the
	// last one possibly being the file's final newline), the start of the file, or the cap.
	offset := info.Size()
	var buf []byte
	for offset > 0 && bytes.Count(buf, []byte{'\n'}) <= n && len(buf) < maxOutputReadBytes {
		size := min(int64(outputReadBlock), offset)
		offset -= size
		block := make([]byte, size)
		if _, err := file.ReadAt(block, offset); err != nil && !errors.Is(err, io.EOF) {
			return nil, false, err
		}
		buf = append(block, buf...)
	}

	all := strings.Split(strings.TrimSuffix(string(buf), "\n"), "\n")
	if offset > 0 && len(all) > 1 {
		// The first line may have started before what was read: drop it, unless it's all there
		// is (one line longer than the read cap).
		all = all[1:]
	}
	if len(all) == 1 && all[0] == "" {
		all = nil
	}
	truncated = offset > 0 || len(all) > n
	if len(all) > n {
		all = all[len(all)-n:]
	}
	for i, line := range all {
		all[i] = cutLine(strings.TrimSuffix(line, "\r"))
	}
	return all, truncated, nil
}

func cutLine(line string) string {
	if len(line) <= maxOutputLineBytes {
		return line
	}
	cut := line[:maxOutputLineBytes]
	for !utf8.ValidString(cut) { // don't split a multi-byte character
		cut = cut[:len(cut)-1]
	}
	return fmt.Sprintf("%s… [%d more bytes]", cut, len(line)-len(cut))
}
