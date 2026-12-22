package handlers

import (
	"seanime/internal/directstream"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestClientAudioSupport(t *testing.T) {
	require.Nil(t, clientAudioSupport([]string{"AC3"}, nil), "a client that didn't report HLS support didn't report its audio support")

	canPlayHls := false
	require.Equal(t,
		&directstream.ClientAudioSupport{UnsupportedCodecs: []string{"AC3", "DTS"}, CanPlayHls: false},
		clientAudioSupport([]string{"AC3", "DTS"}, &canPlayHls))

	canPlayHls = true
	require.Equal(t, &directstream.ClientAudioSupport{CanPlayHls: true}, clientAudioSupport(nil, &canPlayHls))
}
