package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestProjectfileArgument(t *testing.T) {
	got, err := projectfileArgument([]string{"Projectfile"})
	require.NoError(t, err)
	assert.Equal(t, "Projectfile", got)

	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "which Projectfile should it run?"},
		{[]string{"Projectfile", "-verbose"}, "flags go before the Projectfile: ldev -verbose Projectfile"},
		{[]string{"Projectfile", "-server", "localhost:1"}, "flags go before the Projectfile: ldev -server localhost:1 Projectfile"},
		{[]string{"a", "b"}, "expected one Projectfile, got 2 arguments: a b"},
	} {
		_, err := projectfileArgument(tc.args)
		assert.EqualError(t, err, tc.want, "args %q", tc.args)
	}
}
