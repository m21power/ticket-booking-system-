package services

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTokenGenerator(t *testing.T) {
	g := NewTokenGenerator()

	a, err := g.Generate()
	require.NoError(t, err)
	b, err := g.Generate()
	require.NoError(t, err)

	require.NotEqual(t, a, b)
	require.GreaterOrEqual(t, len(a), 43) // 32 bytes in base64
	require.Equal(t, g.Hash(a), g.Hash(a), "hash is deterministic")
	require.NotEqual(t, g.Hash(a), g.Hash(b))
	require.NotEqual(t, a, g.Hash(a))
}
