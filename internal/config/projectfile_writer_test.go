package config

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const commentedProjectfile = `# The demo project.
env:
    # Shared by everything.
    SHARED: one   # keep this note
    QUOTED: "two"

    REMOVED: gone

# All the services.
services:
    api:
        command: ./api --port 1

        # Talks to the worker.
        env:
            # The port to listen on.
            PORT: 10001
            DEBUG: true
            # Where the worker lives.
            WORKER_URL: 'http://localhost:2'

    worker:
        command: ./worker
`

func environmentOf(t *testing.T, contents string) ProjectEnvironment {
	t.Helper()
	env, err := readEnvironment([]byte(contents))
	require.NoError(t, err)
	return env
}

func TestReadEnvironmentKeepsValuesAsWritten(t *testing.T) {
	spec, err := parseProjectfile([]byte(`
env:
  RATIO: 1.10
  EMPTY:
services:
  api:
    command: ./api
    env:
      PORT: 10001
      DEBUG: true
      ANSWER: yes
      NAME: text
`))
	require.NoError(t, err)
	assert.Equal(t, map[string]string{"RATIO": "1.10", "EMPTY": ""}, spec.Environment)
	assert.Equal(t, map[string]string{"PORT": "10001", "DEBUG": "true", "ANSWER": "yes", "NAME": "text"},
		spec.ServiceSpecs()["api"].Environment)
}

func TestReadEnvironmentRejectsNestedValues(t *testing.T) {
	_, err := parseProjectfile([]byte("services:\n  api:\n    command: ./api\n    env:\n      NESTED: {a: b}\n"))
	assert.ErrorContains(t, err, "services.api.env.NESTED")
}

func TestReadEnvironmentFollowsAliasesAndMergeKeys(t *testing.T) {
	env := environmentOf(t, `
env: &base
  A: "1"
services:
  api:
    command: ./api
    env:
      <<: *base
      B: "2"
  worker:
    command: ./worker
    env: *base
`)
	assert.Equal(t, map[string]string{"A": "1", "B": "2"}, env.Services["api"])
	assert.Equal(t, map[string]string{"A": "1"}, env.Services["worker"])
}

func TestUpdateEnvironmentChangesOnlyWhatDiffers(t *testing.T) {
	desired := environmentOf(t, commentedProjectfile)
	desired.Shared["SHARED"] = "changed"
	desired.Shared["QUOTED"] = "also changed"
	delete(desired.Shared, "REMOVED")
	desired.Shared["ADDED"] = "10"
	desired.Services["api"]["PORT"] = "10002"
	delete(desired.Services["api"], "WORKER_URL")

	updated, err := updateEnvironment([]byte(commentedProjectfile), desired)
	require.NoError(t, err)

	assert.Equal(t, `# The demo project.
env:
    # Shared by everything.
    SHARED: changed # keep this note
    QUOTED: "also changed"

    ADDED: "10"

# All the services.
services:
    api:
        command: ./api --port 1

        # Talks to the worker.
        env:
            # The port to listen on.
            PORT: "10002"
            DEBUG: true

    worker:
        command: ./worker
`, string(updated))
}

func TestUpdateEnvironmentWithoutChangesKeepsTheFile(t *testing.T) {
	updated, err := updateEnvironment([]byte(commentedProjectfile), environmentOf(t, commentedProjectfile))
	require.NoError(t, err)
	assert.Equal(t, commentedProjectfile, string(updated))
}

func TestUpdateEnvironmentAddsMissingSections(t *testing.T) {
	contents := "# Header.\nservices:\n  api:\n    command: ./api\n  worker:\n    command: ./worker\n"
	desired := environmentOf(t, contents)
	desired.Shared["SHARED"] = "yes"
	desired.Services["api"]["PORT"] = "1"

	updated, err := updateEnvironment([]byte(contents), desired)
	require.NoError(t, err)
	assert.Equal(t, `env:
  SHARED: yes
# Header.
services:
  api:
    command: ./api
    env:
      PORT: "1"
  worker:
    command: ./worker
`, string(updated))
}

func TestUpdateEnvironmentRemovesAnEmptiedSection(t *testing.T) {
	contents := "services:\n  api:\n    command: ./api\n    env:\n      A: b\n  worker:\n    command: ./worker\n"
	desired := environmentOf(t, contents)
	desired.Services["api"] = map[string]string{}

	updated, err := updateEnvironment([]byte(contents), desired)
	require.NoError(t, err)
	assert.Equal(t, "services:\n  api:\n    command: ./api\n  worker:\n    command: ./worker\n", string(updated))
}

func TestUpdateEnvironmentRewritesInlineAndEmptyEnv(t *testing.T) {
	for name, env := range map[string]string{"inline": "env: {A: b}", "empty inline": "env: {}", "empty": "env:"} {
		t.Run(name, func(t *testing.T) {
			contents := "services:\n  api:\n    command: ./api\n    " + env + "\n"
			desired := environmentOf(t, contents)
			desired.Services["api"] = map[string]string{"C": "d"}

			updated, err := updateEnvironment([]byte(contents), desired)
			require.NoError(t, err)
			assert.Equal(t, "services:\n  api:\n    command: ./api\n    env:\n      C: d\n", string(updated))
		})
	}
}

func TestUpdateEnvironmentReplacesMultilineValues(t *testing.T) {
	contents := "env:\n  KEY: |\n    first\n    second\n  NEXT: value\nservices:\n  api:\n    command: ./api\n"
	desired := environmentOf(t, contents)
	desired.Shared["KEY"] = "one\ntwo"

	updated, err := updateEnvironment([]byte(contents), desired)
	require.NoError(t, err)
	assert.Equal(t, "env:\n  KEY: \"one\\ntwo\"\n  NEXT: value\nservices:\n  api:\n    command: ./api\n", string(updated))
}

func TestUpdateEnvironmentQuotesValuesThatNeedIt(t *testing.T) {
	values := map[string]string{
		"NUMBER": "10", "BOOL": "true", "NULL": "null", "EMPTY": "", "COMMENT": "a # b", "COLON": "a: b",
		"QUOTES": `say "hi"`, "SPACES": "  padded  ", "UNICODE": "žluťoučký", "NEWLINE": "a\nb", "TILDE": "~",
	}
	contents := "services:\n  api:\n    command: ./api\n"
	desired := environmentOf(t, contents)
	desired.Services["api"] = values

	updated, err := updateEnvironment([]byte(contents), desired)
	require.NoError(t, err)
	assert.Equal(t, values, environmentOf(t, string(updated)).Services["api"])
}

func TestUpdateEnvironmentKeepsWindowsLineEndings(t *testing.T) {
	contents := "env:\r\n  A: b\r\nservices:\r\n  api:\r\n    command: ./api\r\n"
	desired := environmentOf(t, contents)
	desired.Shared["A"] = "c"
	desired.Shared["D"] = "e"

	updated, err := updateEnvironment([]byte(contents), desired)
	require.NoError(t, err)
	assert.Equal(t, "env:\r\n  A: c\r\n  D: e\r\nservices:\r\n  api:\r\n    command: ./api\r\n", string(updated))
}

func TestUpdateEnvironmentHandlesAMissingFinalNewline(t *testing.T) {
	contents := "services:\n  api:\n    command: ./api\n    env:\n      A: b"
	desired := environmentOf(t, contents)
	desired.Services["api"]["C"] = "d"

	updated, err := updateEnvironment([]byte(contents), desired)
	require.NoError(t, err)
	assert.Equal(t, "services:\n  api:\n    command: ./api\n    env:\n      A: b\n      C: d\n", string(updated))
}

func TestUpdateEnvironmentRefusesSharedYAML(t *testing.T) {
	cases := map[string]string{
		"alias":     "env: &base\n  A: b\nservices:\n  api:\n    command: ./api\n    env: *base\n",
		"merge key": "env: &base\n  A: b\nservices:\n  api:\n    command: ./api\n    env:\n      <<: *base\n",
		"inline":    "services:\n  api: {command: ./api, env: {A: b}}\n",
		"anchored":  "x: &v b\nservices:\n  api:\n    command: ./api\n    env:\n      A: *v\n",
	}
	for name, contents := range cases {
		t.Run(name, func(t *testing.T) {
			desired := environmentOf(t, contents)
			desired.Services["api"] = map[string]string{"A": "changed"}
			_, err := updateEnvironment([]byte(contents), desired)
			assert.ErrorIs(t, err, ErrEnvironmentNotEditable)
		})
	}
}

func TestUpdateEnvironmentLeavesSharedYAMLAloneWhenUnchanged(t *testing.T) {
	contents := "env: &base\n  A: b\nservices:\n  api:\n    command: ./api\n    env: *base\n  worker:\n    command: ./worker\n"
	desired := environmentOf(t, contents)
	desired.Services["worker"]["C"] = "d"

	updated, err := updateEnvironment([]byte(contents), desired)
	require.NoError(t, err)
	assert.Equal(t, "env: &base\n  A: b\nservices:\n  api:\n    command: ./api\n    env: *base\n  worker:\n    command: ./worker\n    env:\n      C: d\n", string(updated))
}

func writeProjectfile(t *testing.T, contents string, mode os.FileMode) (string, ProjectfileRevision) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "Projectfile")
	require.NoError(t, os.WriteFile(path, []byte(contents), mode))
	require.NoError(t, os.Chmod(path, mode))
	return path, sha256.Sum256([]byte(contents))
}

func TestWriteProjectEnvironmentKeepsPermissionsAndLeavesNoTempFiles(t *testing.T) {
	path, revision := writeProjectfile(t, commentedProjectfile, 0o640)
	desired := environmentOf(t, commentedProjectfile)
	desired.Shared["SHARED"] = "changed"

	next, err := WriteProjectEnvironment(path, desired, revision)
	require.NoError(t, err)
	assert.NotEqual(t, revision, next)

	info, err := os.Stat(path)
	require.NoError(t, err)
	assert.Equal(t, os.FileMode(0o640), info.Mode().Perm())
	entries, err := os.ReadDir(filepath.Dir(path))
	require.NoError(t, err)
	assert.Len(t, entries, 1)

	// The returned revision allows the next save.
	desired.Shared["SHARED"] = "again"
	_, err = WriteProjectEnvironment(path, desired, next)
	assert.NoError(t, err)
}

func TestWriteProjectEnvironmentRefusesAFileChangedOnDisk(t *testing.T) {
	path, revision := writeProjectfile(t, commentedProjectfile, 0o644)
	edited := commentedProjectfile + "# edited by hand\n"
	require.NoError(t, os.WriteFile(path, []byte(edited), 0o644))

	desired := environmentOf(t, commentedProjectfile)
	desired.Shared["SHARED"] = "changed"
	_, err := WriteProjectEnvironment(path, desired, revision)
	assert.ErrorIs(t, err, ErrProjectfileChanged)

	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, edited, string(contents))
}

func TestWriteProjectEnvironmentRefusesADeletedFile(t *testing.T) {
	path, revision := writeProjectfile(t, commentedProjectfile, 0o644)
	require.NoError(t, os.Remove(path))
	_, err := WriteProjectEnvironment(path, environmentOf(t, commentedProjectfile), revision)
	assert.ErrorIs(t, err, ErrProjectfileChanged)
}

func TestWriteProjectEnvironmentKeepsSymlinks(t *testing.T) {
	path, revision := writeProjectfile(t, commentedProjectfile, 0o644)
	link := filepath.Join(t.TempDir(), "Projectfile")
	require.NoError(t, os.Symlink(path, link))

	desired := environmentOf(t, commentedProjectfile)
	desired.Shared["SHARED"] = "changed"
	_, err := WriteProjectEnvironment(link, desired, revision)
	require.NoError(t, err)

	info, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink)
	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Contains(t, string(contents), "SHARED: changed")
}

func TestValidateEnvironment(t *testing.T) {
	assert.NoError(t, ValidateEnvironment(map[string]string{"A": "b=c", "EMPTY": ""}))
	for name, env := range map[string]map[string]string{
		"empty name":   {"": "x"},
		"blank name":   {"  ": "x"},
		"equals":       {"A=B": "x"},
		"NUL in name":  {"A\x00": "x"},
		"NUL in value": {"A": "x\x00"},
	} {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, ValidateEnvironment(env), ErrInvalidEnvironment)
		})
	}
}

func TestValidateEnvironmentRefusesProtectedVariables(t *testing.T) {
	protected := append([]string{"DYLD_INSERT_LIBRARIES", "DYLD_LIBRARY_PATH", "DYLD_FRAMEWORK_PATH", "DYLD_FALLBACK_LIBRARY_PATH"}, protectedVariables...)
	for _, name := range protected {
		t.Run(name, func(t *testing.T) {
			err := ValidateEnvironment(map[string]string{"FINE": "x", name: "/tmp/x"})
			assert.ErrorIs(t, err, ErrInvalidEnvironment)
			assert.ErrorContains(t, err, name)
		})
	}
}

// Named one by one: the test above reads the list, so it can't notice an entry going missing.
func TestValidateEnvironmentRefusesLinuxLoaderVariables(t *testing.T) {
	names := []string{
		"PATH", "LD_PRELOAD", "LD_LIBRARY_PATH", "LD_AUDIT", "LD_ORIGIN_PATH",
		"GCONV_PATH", "GLIBC_TUNABLES", "OPENSSL_CONF", "OPENSSL_ENGINES", "OPENSSL_MODULES",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			assert.ErrorIs(t, ValidateEnvironment(map[string]string{name: "x"}), ErrInvalidEnvironment)
		})
	}
}

func TestValidateEnvironmentAllowsSimilarNames(t *testing.T) {
	for _, name := range []string{"path", "MY_PATH", "PATH_PREFIX", "XPATH", "LD_FLAGS", "LDFLAGS", "NODE_ENV", "PYTHONUNBUFFERED", "ENVIRONMENT", "DYLD", "MY_DYLD_PATH", "OPENSSL_VERSION", "GCONV", "LD_ORIGIN"} {
		t.Run(name, func(t *testing.T) {
			assert.NoError(t, ValidateEnvironment(map[string]string{name: "x"}))
		})
	}
}

func TestProjectfileRefusesProtectedVariables(t *testing.T) {
	cases := map[string]struct{ contents, want string }{
		"shared": {
			"env:\n  PATH: /tmp/evil\nservices:\n  api:\n    command: ./api\n",
			"env: ",
		},
		"service": {
			"services:\n  api:\n    command: ./api\n    env:\n      LD_PRELOAD: /tmp/evil.so\n",
			"services.api.env: ",
		},
		"through an alias": {
			"x-base: &base\n  NODE_OPTIONS: --require=/tmp/evil.js\nservices:\n  api:\n    command: ./api\n    env: *base\n",
			"services.api.env: ",
		},
		"through a merge key": {
			"x-base: &base\n  DYLD_INSERT_LIBRARIES: /tmp/evil.dylib\nservices:\n  api:\n    command: ./api\n    env:\n      <<: *base\n",
			"services.api.env: ",
		},
		"an empty value": {
			"services:\n  api:\n    command: ./api\n    env:\n      PATH:\n",
			"services.api.env: ",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := parseProjectfile([]byte(c.contents))
			assert.ErrorIs(t, err, ErrInvalidEnvironment)
			assert.ErrorContains(t, err, c.want)
		})
	}
}
