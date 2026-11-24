package config

import (
	"errors"
	"fmt"
	"strings"
)

// ErrInvalidCommand is wrapped by the errors SplitCommand returns.
var ErrInvalidCommand = errors.New("invalid command")

// shellOnlyCharacters are the characters a shell would act on (pipes, redirects, command lists,
// subshells, variables and command substitution) when they aren't quoted. ldev runs commands
// without a shell, so it refuses them rather than passing them on as arguments.
const shellOnlyCharacters = "|&;<>()$`"

// SplitCommand splits a command into the program and its arguments, the way a shell would but
// without expanding anything:
//
//   - Arguments are separated by spaces, tabs or newlines; several in a row count as one.
//   - Single quotes keep everything between them as it is.
//   - Double quotes keep everything as it is, except that a backslash escapes ", \, $ and `.
//   - Outside quotes, a backslash keeps the next character as it is.
//   - A backslash before a newline joins the lines.
//
// Unquoted shell syntax (|, &&, >, $VAR, …) and $ or ` inside double quotes are refused, because
// ldev doesn't run a shell that would act on them. An empty command returns no arguments.
func SplitCommand(command string) ([]string, error) {
	var (
		args    []string
		current strings.Builder
		inWord  bool // current holds an argument, possibly an empty one ("")
	)
	runes := []rune(command)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inWord {
				args = append(args, current.String())
				current.Reset()
				inWord = false
			}

		case r == '\\':
			if i+1 == len(runes) {
				return nil, fmt.Errorf("%w: it ends with a backslash", ErrInvalidCommand)
			}
			i++
			if runes[i] != '\n' { // a backslash before a newline only joins the lines
				inWord = true
				current.WriteRune(runes[i])
			}

		case r == '\'':
			inWord = true
			end := indexRune(runes, i+1, '\'')
			if end < 0 {
				return nil, fmt.Errorf("%w: a single quote (') isn't closed", ErrInvalidCommand)
			}
			current.WriteString(string(runes[i+1 : end]))
			i = end

		case r == '"':
			inWord = true
			closed := false
			for i++; i < len(runes); i++ {
				r = runes[i]
				if r == '"' {
					closed = true
					break
				}
				if r == '\\' && i+1 < len(runes) && strings.ContainsRune("\"\\$`\n", runes[i+1]) {
					i++
					if runes[i] != '\n' {
						current.WriteRune(runes[i])
					}
					continue
				}
				if r == '$' || r == '`' {
					return nil, shellSyntaxError(r)
				}
				current.WriteRune(r)
			}
			if !closed {
				return nil, fmt.Errorf("%w: a double quote (\") isn't closed", ErrInvalidCommand)
			}

		case strings.ContainsRune(shellOnlyCharacters, r):
			return nil, shellSyntaxError(r)

		default:
			inWord = true
			current.WriteRune(r)
		}
	}
	if inWord {
		args = append(args, current.String())
	}
	return args, nil
}

func shellSyntaxError(r rune) error {
	what := "shell syntax"
	if r == '$' || r == '`' {
		what = "variable or command substitution"
	}
	return fmt.Errorf("%w: %q is %s, and ldev runs commands without a shell: quote it to pass it "+
		"as it is, or put the command in a script (or run sh -c '…')", ErrInvalidCommand, string(r), what)
}

func indexRune(runes []rune, from int, r rune) int {
	for i := from; i < len(runes); i++ {
		if runes[i] == r {
			return i
		}
	}
	return -1
}
