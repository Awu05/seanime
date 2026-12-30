package transcoder

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"seanime/internal/mediastream/videofile"
	"seanime/internal/util"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const fakeFfmpegEnv = "SEANIME_TEST_FAKE_FFMPEG"

// stuckFfmpegEnv makes the fake ffmpeg ignore requests to quit.
const stuckFfmpegEnv = "SEANIME_TEST_STUCK_FFMPEG"

// TestMain lets the test binary stand in for ffmpeg.
func TestMain(m *testing.M) {
	if os.Getenv(fakeFfmpegEnv) != "" {
		runFakeFfmpeg()
		return
	}
	os.Exit(m.Run())
}

// runFakeFfmpeg lists a finished segment every 50ms. Like ffmpeg, it lists the segment it was writing when told to quit.
// It then leaves a file for stoppedEncoder.
func runFakeFfmpeg() {
	segment := 0
	for i, arg := range os.Args {
		if arg == "-segment_start_number" {
			segment, _ = strconv.Atoi(os.Args[i+1])
		}
	}
	start := segment
	outPath := os.Args[len(os.Args)-1]
	format := filepath.Base(outPath) + "\n"
	quit := make(chan struct{})
	go func() {
		_, _ = os.Stdin.Read(make([]byte, 1))
		if os.Getenv(stuckFfmpegEnv) == "" {
			close(quit)
		}
	}()
	for ; ; segment++ {
		select {
		case <-quit:
			fmt.Printf(format, segment)
			_ = os.WriteFile(filepath.Join(filepath.Dir(outPath), fmt.Sprintf("stopped-%d", start)), nil, 0644)
			return
		case <-time.After(50 * time.Millisecond):
			fmt.Printf(format, segment)
		}
	}
}

func newFakeAudioStream(t *testing.T) *AudioStream {
	t.Helper()
	t.Setenv(fakeFfmpegEnv, "1")
	exe, err := os.Executable()
	require.NoError(t, err)
	logger := util.NewLogger()
	settings := &Settings{FfmpegPath: exe}
	as := NewAudioStream(&FileStream{
		Out:       t.TempDir(),
		Info:      &videofile.MediaInfo{Duration: 600},
		Keyframes: GetEstimatedKeyframes(600, 2, "sha"),
	}, 0, logger, settings)
	t.Cleanup(func() {
		as.Kill()
		time.Sleep(100 * time.Millisecond)
	})
	return as
}

// stoppedEncoder reports whether the encoder that started at the given segment was told to quit.
func stoppedEncoder(as *AudioStream, start int) bool {
	_, err := os.Stat(filepath.Join(as.file.Out, fmt.Sprintf("stopped-%d", start)))
	return err == nil
}

func requireSegment(t *testing.T, as *AudioStream, segment int32) {
	t.Helper()
	result := make(chan error, 1)
	go func() {
		_, err := as.GetSegment(segment)
		result <- err
	}()
	select {
	case err := <-result:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatalf("segment %d was never encoded", segment)
	}
}

func TestStreamEncodesAgainAfterBeingKilled(t *testing.T) {
	as := newFakeAudioStream(t)
	requireSegment(t, as, 0)
	as.Kill()
	require.Eventually(t, func() bool { return stoppedEncoder(as, 0) }, 2*time.Second, 5*time.Millisecond)

	requireSegment(t, as, 150)
	requireSegment(t, as, 152)
}

func TestEncoderThatDoesNotQuitIsKilled(t *testing.T) {
	previousTimeout := encoderQuitTimeout
	encoderQuitTimeout = 100 * time.Millisecond
	t.Setenv(stuckFfmpegEnv, "1")
	as := newFakeAudioStream(t)
	var logs syncBuffer
	previousLogger := streamLogger
	logger := zerolog.New(&logs)
	streamLogger = &logger
	t.Cleanup(func() {
		encoderQuitTimeout = previousTimeout
		streamLogger = previousLogger
	})

	requireSegment(t, as, 0)
	as.Kill()

	require.Eventually(t, func() bool {
		return strings.Contains(logs.String(), "ffmpeg process failed") || strings.Contains(logs.String(), "ffmpeg process was terminated")
	}, 3*time.Second, 10*time.Millisecond, "the process is still running")
}

type syncBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestKillingOneEncoderKeepsTheOthers(t *testing.T) {
	as := newFakeAudioStream(t)
	requireSegment(t, as, 0)

	waiting := make(chan error, 1)
	go func() {
		_, err := as.GetSegment(203)
		waiting <- err
	}()
	require.Eventually(t, func() bool {
		as.headsLock.RLock()
		defer as.headsLock.RUnlock()
		return len(as.heads) == 2
	}, time.Second, time.Millisecond)

	as.lockHeads()
	as.KillHead(0)
	as.unlockHeads()

	select {
	case err := <-waiting:
		require.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("the other encoder was stopped too")
	}
	require.Eventually(t, func() bool { return stoppedEncoder(as, 0) }, 2*time.Second, 5*time.Millisecond)
	require.False(t, stoppedEncoder(as, 203))
}

func TestKilledEncoderDoesNotFinishItsLastSegment(t *testing.T) {
	as := newFakeAudioStream(t)
	requireSegment(t, as, 0)

	as.lockHeads()
	next := as.heads[0].segment + 1
	as.KillHead(0)
	as.unlockHeads()
	time.Sleep(200 * time.Millisecond)

	as.segmentsLock.RLock()
	defer as.segmentsLock.RUnlock()
	require.False(t, as.isSegmentReady(next), "it was cut short, so it has to be encoded again")
}
