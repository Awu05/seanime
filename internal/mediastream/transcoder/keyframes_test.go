package transcoder

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadKeyframes(t *testing.T) {
	dummy := []float64{0, 2, 4}
	for _, tt := range []struct {
		count int
		want  int
	}{{1, len(dummy)}, {2, 2}, {99, 99}, {100, 100}, {101, 101}, {300, 300}, {1301, 1301}} {
		t.Run(fmt.Sprint(tt.count), func(t *testing.T) {
			var packets strings.Builder
			for i := range tt.count {
				_, _ = fmt.Fprintf(&packets, "%d.000000,K__\n%d.500000,___\n", i, i)
			}
			kf := &Keyframe{info: &KeyframeInfo{}}
			kf.info.ready.Add(1)

			require.NoError(t, kf.read(strings.NewReader(packets.String()), func() ([]float64, error) { return dummy, nil }))

			length, isDone := kf.Length()
			require.True(t, isDone)
			require.EqualValues(t, tt.want, length)
			require.IsIncreasing(t, kf.Slice(0, length))
		})
	}
}
