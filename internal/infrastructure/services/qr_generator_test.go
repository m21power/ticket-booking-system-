package services

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func TestQRGenerator(t *testing.T) {
	g := NewQRGenerator("secret-a")
	id := uuid.New()

	require.Equal(t, g.Token(id), g.Token(id), "token is deterministic")
	require.NotEqual(t, g.Token(id), g.Token(uuid.New()))
	require.NotEqual(t, g.Token(id), NewQRGenerator("secret-b").Token(id), "depends on the secret")
	require.Contains(t, g.Token(id), id.String())

	h := g.Hash(g.Token(id))
	require.Len(t, h, 64)
	require.NotEqual(t, g.Token(id), h)
	require.Equal(t, h, g.Hash(g.Token(id)))
}
