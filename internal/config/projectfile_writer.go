package config

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

var (
	// ErrProjectfileChanged is returned instead of overwriting a Projectfile that was changed on
	// disk since localdev read it.
	ErrProjectfileChanged = errors.New("the Projectfile changed on disk")
	// ErrEnvironmentNotEditable is returned for an env written in a way localdev can't update
	// without changing what other parts of the file mean, like a YAML anchor shared by services.
	ErrEnvironmentNotEditable = errors.New("this env can't be updated automatically")
)

// ProjectfileRevision identifies the contents of a Projectfile.
type ProjectfileRevision [sha256.Size]byte

// defaultIndentStep indents a new env in a file with no nested mapping to copy the indent from.
const defaultIndentStep = 2

// WriteProjectEnvironment updates the env sections of the Projectfile at path to match desired, and
// returns the revision of the new file. Only the lines of variables that changed are rewritten:
// comments, key order and formatting elsewhere stay as they are. The file is replaced atomically.
//
// It returns ErrProjectfileChanged, without writing, if the file isn't at the given revision.
func WriteProjectEnvironment(path string, desired ProjectEnvironment, revision ProjectfileRevision) (ProjectfileRevision, error) {
	contents, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return revision, fmt.Errorf("%w: %s no longer exists", ErrProjectfileChanged, path)
	}
	if err != nil {
		return revision, err
	}
	if sha256.Sum256(contents) != revision {
		return revision, fmt.Errorf("%w: %s was edited after localdev read it", ErrProjectfileChanged, path)
	}

	updated, err := updateEnvironment(contents, desired)
	if err != nil {
		return revision, err
	}
	if bytes.Equal(updated, contents) {
		return revision, nil
	}
	if err := replaceFile(path, updated); err != nil {
		return revision, fmt.Errorf("could not write %s: %w", path, err)
	}
	return sha256.Sum256(updated), nil
}

// replaceFile writes contents to a temporary file next to path and renames it over path, so a
// crash can't leave a half-written file. The file keeps its permissions, and a symlink stays a
// symlink: the file it points to is the one replaced.
func replaceFile(path string, contents []byte) error {
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	info, err := os.Stat(target)
	if err != nil {
		return err
	}

	temp, err := os.CreateTemp(filepath.Dir(target), "."+filepath.Base(target)+".*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name()) // fails harmlessly once the file has been renamed

	if _, err := temp.Write(contents); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Chmod(info.Mode().Perm()); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	return os.Rename(temp.Name(), target)
}

// updateEnvironment returns contents with its env sections changed to match desired.
//
// It edits the text rather than re-encoding the parsed YAML, because encoding drops blank lines
// and normalizes indentation. The parsed nodes only say which lines to touch. The result is parsed
// again and refused unless it means exactly what was asked for.
func updateEnvironment(contents []byte, desired ProjectEnvironment) ([]byte, error) {
	root, err := projectfileRoot(contents)
	if err != nil {
		return nil, err
	}
	if root == nil {
		return nil, fmt.Errorf("%w: the Projectfile has no top-level mapping", ErrEnvironmentNotEditable)
	}

	editor := newProjectfileEditor(contents, root)
	if err := editor.updateScope(root, "env", desired.Shared, editor.newSharedEnvLine); err != nil {
		return nil, err
	}

	_, services := mappingEntry(root, "services")
	services = resolveAlias(services)
	for _, name := range slices.Sorted(maps.Keys(desired.Services)) {
		var service *yaml.Node
		if services != nil && services.Kind == yaml.MappingNode {
			_, service = mappingEntry(services, name)
		}
		env := desired.Services[name]
		if service == nil {
			if len(env) == 0 {
				continue
			}
			return nil, fmt.Errorf("%w: the service %q is no longer in the Projectfile", ErrProjectfileChanged, name)
		}
		scope := fmt.Sprintf("services.%s.env", name)
		newEnvLine := func() int { return editor.newServiceEnvLine(service) }
		if err := editor.updateScope(service, scope, env, newEnvLine); err != nil {
			return nil, err
		}
	}

	if len(editor.edits) == 0 {
		return contents, nil
	}
	updated := editor.apply()
	if err := verifyEnvironmentUpdate(contents, updated, desired); err != nil {
		return nil, err
	}
	return updated, nil
}

// verifyEnvironmentUpdate checks that after has the desired env, and that nothing else changed.
func verifyEnvironmentUpdate(before, after []byte, desired ProjectEnvironment) error {
	failed := func(reason string) error {
		return fmt.Errorf("%w: %s; edit the Projectfile by hand", ErrEnvironmentNotEditable, reason)
	}

	got, err := readEnvironment(after)
	if err != nil {
		return failed(err.Error())
	}
	if !maps.Equal(got.Shared, desired.Shared) {
		return failed("the updated top-level env would not match")
	}
	for name, env := range desired.Services {
		if !maps.Equal(got.Services[name], env) {
			return failed(fmt.Sprintf("the updated env of %q would not match", name))
		}
	}

	restBefore, err := withoutEnvironment(before)
	if err != nil {
		return failed(err.Error())
	}
	restAfter, err := withoutEnvironment(after)
	if err != nil {
		return failed(err.Error())
	}
	if !reflect.DeepEqual(restBefore, restAfter) {
		return failed("the update would change more than the env sections")
	}
	return nil
}

// withoutEnvironment decodes a Projectfile and removes its env sections.
func withoutEnvironment(contents []byte) (map[string]any, error) {
	var document map[string]any
	if err := yaml.Unmarshal(contents, &document); err != nil {
		return nil, err
	}
	delete(document, "env")
	if services, ok := document["services"].(map[string]any); ok {
		for _, service := range services {
			if spec, ok := service.(map[string]any); ok {
				delete(spec, "env")
			}
		}
	}
	return document, nil
}

// lineEdit replaces the lines [start, end) with lines. start == end inserts.
type lineEdit struct {
	start, end int
	lines      []string
}

// projectfileEditor collects line edits. Line numbers are zero-based; yaml.Node's are one-based.
type projectfileEditor struct {
	root       *yaml.Node
	lines      []string // with their line endings
	lineEnding string
	indentStep int
	edits      []lineEdit
}

func newProjectfileEditor(contents []byte, root *yaml.Node) *projectfileEditor {
	lines := strings.SplitAfter(string(contents), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	editor := &projectfileEditor{root: root, lines: lines, lineEnding: "\n", indentStep: defaultIndentStep}
	if len(lines) > 0 && strings.HasSuffix(lines[0], "\r\n") {
		editor.lineEnding = "\r\n"
	}

	key, services := mappingEntry(root, "services")
	if services != nil && services.Kind == yaml.MappingNode && services.Style&yaml.FlowStyle == 0 &&
		len(services.Content) > 0 && services.Content[0].Column > key.Column {
		editor.indentStep = services.Content[0].Column - key.Column
	}
	return editor
}

// updateScope makes the env entry of owner match desired. newEnvLine says where to add the entry
// if owner has none.
func (e *projectfileEditor) updateScope(owner *yaml.Node, scope string, desired map[string]string, newEnvLine func() int) error {
	target := resolveAlias(owner)
	if target.Kind != yaml.MappingNode {
		if len(desired) == 0 {
			return nil
		}
		return fmt.Errorf("%w: the owner of %s isn't a mapping", ErrEnvironmentNotEditable, scope)
	}

	key, value := mappingEntry(target, "env")
	current := map[string]string{}
	if key != nil {
		var err error
		if current, err = scalarEnvironment(value, scope); err != nil {
			return err
		}
	}
	if maps.Equal(current, desired) {
		return nil
	}

	if owner.Kind == yaml.AliasNode || owner.Anchor != "" || target.Style&yaml.FlowStyle != 0 || (key != nil && sharesYAMLNodes(value)) {
		return fmt.Errorf("%w: %s uses YAML anchors, aliases or inline {…} syntax; edit it by hand", ErrEnvironmentNotEditable, scope)
	}

	if key == nil {
		indent := target.Content[0].Column - 1
		line := newEnvLine()
		e.edits = append(e.edits, lineEdit{line, line, e.envBlock(indent, desired)})
		return nil
	}

	first, last := key.Line-1, e.entryLastLine(key, value)
	switch {
	case len(desired) == 0:
		e.edits = append(e.edits, lineEdit{start: e.entryFirstLine(key), end: last + 1})
	case value.Kind != yaml.MappingNode || value.Style&yaml.FlowStyle != 0 || len(value.Content) == 0:
		// `env:`, `env: {}` or `env: {A: b}`: written again as a block.
		e.edits = append(e.edits, lineEdit{first, last + 1, e.envBlock(key.Column-1, desired)})
	default:
		return e.updateEntries(value, desired)
	}
	return nil
}

// sharesYAMLNodes reports whether changing an env would also affect other parts of the file.
func sharesYAMLNodes(env *yaml.Node) bool {
	if env.Kind == yaml.AliasNode || env.Anchor != "" {
		return true
	}
	for i := 0; i+1 < len(env.Content); i += 2 {
		name, value := env.Content[i], env.Content[i+1]
		if name.Tag == "!!merge" || value.Kind == yaml.AliasNode || value.Anchor != "" {
			return true
		}
	}
	return false
}

// updateEntries changes, removes and adds single variables of a block mapping.
func (e *projectfileEditor) updateEntries(env *yaml.Node, desired map[string]string) error {
	existing := map[string]struct{}{}
	lastLine := 0
	for i := 0; i+1 < len(env.Content); i += 2 {
		key, value := env.Content[i], env.Content[i+1]
		existing[key.Value] = struct{}{}
		last := e.entryLastLine(key, value)
		lastLine = max(lastLine, last)

		want, keep := desired[key.Value]
		switch {
		case !keep:
			e.edits = append(e.edits, lineEdit{start: e.entryFirstLine(key), end: last + 1})
		case scalarText(value) != want:
			line, err := renderEntry(key, value, want)
			if err != nil {
				return err
			}
			e.edits = append(e.edits, lineEdit{key.Line - 1, last + 1, []string{line + e.lineEnding}})
		}
	}

	var added []string
	indent := strings.Repeat(" ", env.Content[0].Column-1)
	for _, name := range slices.Sorted(maps.Keys(desired)) {
		if _, ok := existing[name]; ok {
			continue
		}
		line, err := renderNewEntry(name, desired[name])
		if err != nil {
			return err
		}
		added = append(added, indent+line+e.lineEnding)
	}
	if len(added) > 0 {
		e.edits = append(e.edits, lineEdit{lastLine + 1, lastLine + 1, added})
	}
	return nil
}

func scalarText(value *yaml.Node) string {
	if value.Tag == "!!null" {
		return ""
	}
	return value.Value
}

// renderEntry writes a changed variable, keeping its indent, quoting style and trailing comment.
func renderEntry(key, value *yaml.Node, want string) (string, error) {
	name, err := renderScalar(key.Value, key.Style)
	if err != nil {
		return "", err
	}
	text, err := renderScalar(want, value.Style)
	if err != nil {
		return "", err
	}
	line := strings.Repeat(" ", key.Column-1) + name + ": " + text
	if comment := cmp.Or(value.LineComment, key.LineComment); comment != "" {
		line += " " + comment
	}
	return line, nil
}

func renderNewEntry(name, value string) (string, error) {
	key, err := renderScalar(name, 0)
	if err != nil {
		return "", err
	}
	text, err := renderScalar(value, 0)
	if err != nil {
		return "", err
	}
	return key + ": " + text, nil
}

// renderScalar encodes a string so it reads back as that string: "10001" stays quoted, otherwise
// YAML would read a number. Quotes are kept when the value had them; values with line breaks are
// double-quoted, which keeps them on one line.
func renderScalar(value string, style yaml.Style) (string, error) {
	node := yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value, Style: style & (yaml.SingleQuotedStyle | yaml.DoubleQuotedStyle)}
	if strings.ContainsAny(value, "\r\n") {
		node.Style = yaml.DoubleQuotedStyle
	}
	encoded, err := yaml.Marshal(&node)
	if err != nil {
		return "", fmt.Errorf("could not encode %q: %w", value, err)
	}
	return strings.TrimSuffix(string(encoded), "\n"), nil
}

// envBlock renders a whole env entry, its variables sorted by name.
func (e *projectfileEditor) envBlock(indent int, env map[string]string) []string {
	prefix := strings.Repeat(" ", indent)
	lines := []string{prefix + "env:" + e.lineEnding}
	for _, name := range slices.Sorted(maps.Keys(env)) {
		line, err := renderNewEntry(name, env[name])
		if err != nil {
			// A string always encodes; verifyEnvironmentUpdate refuses anything unexpected.
			continue
		}
		lines = append(lines, prefix+strings.Repeat(" ", e.indentStep)+line+e.lineEnding)
	}
	return lines
}

// entryFirstLine is the first line of an entry, including the comment directly above its key.
func (e *projectfileEditor) entryFirstLine(key *yaml.Node) int {
	first := key.Line - 1
	if key.HeadComment == "" {
		return first
	}
	for first > 0 && strings.HasPrefix(strings.TrimSpace(e.lines[first-1]), "#") {
		first--
	}
	return first
}

// entryLastLine is the last line of an entry: the lines after its key that are indented deeper.
func (e *projectfileEditor) entryLastLine(key, value *yaml.Node) int {
	indent := key.Column - 1
	singleValue := value.Kind == yaml.ScalarNode && value.Style&(yaml.LiteralStyle|yaml.FoldedStyle) == 0

	last := key.Line - 1
	for i := key.Line; i < len(e.lines); i++ {
		text := strings.TrimRight(e.lines[i], "\r\n")
		trimmed := strings.TrimSpace(text)
		if trimmed == "" {
			continue
		}
		lineIndent := len(text) - len(strings.TrimLeft(text, " "))
		// YAML allows a sequence to sit at the same indent as its key.
		sequenceItem := value.Kind == yaml.SequenceNode && lineIndent == indent && strings.HasPrefix(trimmed, "-")
		if lineIndent <= indent && !sequenceItem {
			break
		}
		if singleValue && strings.HasPrefix(trimmed, "#") {
			break // a comment after the value, not a part of it
		}
		last = i
	}
	return last
}

// newSharedEnvLine puts a new top-level env right above services and the comment describing it.
func (e *projectfileEditor) newSharedEnvLine() int {
	key, _ := mappingEntry(e.root, "services")
	if key == nil {
		return len(e.lines)
	}
	line := key.Line - 1
	for line > 0 && strings.HasPrefix(strings.TrimSpace(e.lines[line-1]), "#") {
		line--
	}
	return line
}

// newServiceEnvLine puts a new service env after the last entry of the service.
func (e *projectfileEditor) newServiceEnvLine(service *yaml.Node) int {
	mapping := resolveAlias(service)
	count := len(mapping.Content)
	return e.entryLastLine(mapping.Content[count-2], mapping.Content[count-1]) + 1
}

// apply returns the text with every edit applied. Edits are applied from the end of the file, so
// the line numbers of the ones still to come stay valid.
func (e *projectfileEditor) apply() []byte {
	lines := slices.Clone(e.lines)
	if count := len(lines); count > 0 && !strings.HasSuffix(lines[count-1], "\n") {
		lines[count-1] += e.lineEnding
	}

	edits := slices.Clone(e.edits)
	slices.SortStableFunc(edits, func(a, b lineEdit) int {
		if a.start != b.start {
			return b.start - a.start
		}
		return b.end - a.end
	})
	for _, edit := range edits {
		lines = slices.Replace(lines, edit.start, edit.end, edit.lines...)
	}
	return []byte(strings.Join(lines, ""))
}
