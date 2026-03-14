package config

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseProjectfileSimpleListOfServices(t *testing.T) {
	data := `
services:
  - a
  - b
  - c
`

	project, err := parseProjectfile([]byte(data))
	assert.NoError(t, err)
	require.NotNil(t, project)
	assert.ElementsMatch(t, []string{"a", "b", "c"}, project.listOfServices)
}

func TestParseProjectfileSimpleMapOfServices(t *testing.T) {
	data := `
services:
  a:
    command: foo
    env:
       ENV_VAR_A: goo
  b:
    command: bar
    env:
       ENV_VAR_B: bar
`

	project, err := parseProjectfile([]byte(data))
	assert.NoError(t, err)
	require.NotNil(t, project)

	fmt.Printf("%v", project)

	specA, ok := project.mapOfServices["a"]
	assert.True(t, ok)
	assert.Equal(t, "foo", specA.Command)
	envA := specA.Environment
	assert.Len(t, envA, 1)

	specB, ok := project.mapOfServices["b"]
	assert.True(t, ok)
	assert.Equal(t, "bar", specB.Command)

	envB := specB.Environment
	assert.Len(t, envB, 1)

}
