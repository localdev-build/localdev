package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSplitCommand(t *testing.T) {
	for _, tc := range []struct {
		command string
		want    []string
	}{
		{"", nil},
		{"   ", nil},
		{"./main", []string{"./main"}},
		{"./main --port 8080", []string{"./main", "--port", "8080"}},
		{"./main  a \t b\n c", []string{"./main", "a", "b", "c"}},
		{`./app "hello world"`, []string{"./app", "hello world"}},
		{`./app 'hello world'`, []string{"./app", "hello world"}},
		{`./app --name="a b" x`, []string{"./app", "--name=a b", "x"}},
		{`./app "" ''`, []string{"./app", "", ""}},
		{`./app it\'s a\ b`, []string{"./app", "it's", "a b"}},
		{`./app "say \"hi\"" "a\\b" "\$5" "c:\temp"`, []string{"./app", `say "hi"`, `a\b`, "$5", `c:\temp`}},
		{`./app 'no \escapes "here"'`, []string{"./app", `no \escapes "here"`}},
		{"./app \\\n --verbose", []string{"./app", "--verbose"}},
		{`sh -c 'echo $PORT | cat > out.log'`, []string{"sh", "-c", "echo $PORT | cat > out.log"}},
		{`./app "a|b" 'x&&y' \$HOME`, []string{"./app", "a|b", "x&&y", "$HOME"}},
		{`./app *.txt ~/x`, []string{"./app", "*.txt", "~/x"}},
		{"/Users/me/My\\ Tools/app", []string{"/Users/me/My Tools/app"}},
	} {
		t.Run(tc.command, func(t *testing.T) {
			got, err := SplitCommand(tc.command)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestSplitCommandRefusesWhatNeedsAShell(t *testing.T) {
	for command, want := range map[string]string{
		`./app | grep x`:      `"|" is shell syntax`,
		`./app && ./other`:    `"&" is shell syntax`,
		`./app > out.log`:     `">" is shell syntax`,
		`./app 2>&1`:          `">" is shell syntax`,
		`./app; ./other`:      `";" is shell syntax`,
		`./app &`:             `"&" is shell syntax`,
		`./app --port $PORT`:  `"$" is variable or command substitution`,
		`./app "$HOME"`:       `"$" is variable or command substitution`,
		"./app `date`":        "\"`\" is variable or command substitution",
		`./app "unterminated`: `a double quote (") isn't closed`,
		`./app 'unterminated`: `a single quote (') isn't closed`,
		`./app trailing\`:     "it ends with a backslash",
		`(cd x && ./app)`:     `"(" is shell syntax`,
		`./app --opt=a$(id)`:  `"$" is variable or command substitution`,
		`./app "${NAME:-x}"`:  `"$" is variable or command substitution`,
		`./app \"$PORT\"`:     `"$" is variable or command substitution`,
	} {
		t.Run(command, func(t *testing.T) {
			_, err := SplitCommand(command)
			require.ErrorIs(t, err, ErrInvalidCommand)
			assert.Contains(t, err.Error(), want)
		})
	}
}

func TestSplitCommandJoinsQuotedParts(t *testing.T) {
	got, err := SplitCommand(`./app "a"'b'c`)
	require.NoError(t, err)
	assert.Equal(t, []string{"./app", "abc"}, got)
}
