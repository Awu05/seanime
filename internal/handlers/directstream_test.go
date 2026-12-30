package handlers

import (
	"seanime/internal/database/models"
	"seanime/internal/directstream"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocalFileTranscodeMode(t *testing.T) {
	require.Equal(t, directstream.TranscodeAsNeeded, localFileTranscodeMode(&models.MediastreamSettings{}))
	require.Equal(t, directstream.TranscodeAlways, localFileTranscodeMode(&models.MediastreamSettings{DisableAutoSwitchToDirectPlay: true}))
	require.Equal(t, directstream.TranscodeNever, localFileTranscodeMode(&models.MediastreamSettings{DirectPlayOnly: true, DisableAutoSwitchToDirectPlay: true}))
}
