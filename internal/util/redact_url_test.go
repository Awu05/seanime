package util

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRedactURLSecrets(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "credentials are redacted",
			in:   "https://127.0.0.1:43211/api/v1/torrentstream/stream/ep.mkv?auth_token=secret1&clientId=c1&token=secret2",
			want: "https://127.0.0.1:43211/api/v1/torrentstream/stream/ep.mkv?auth_token=REDACTED&clientId=c1&token=REDACTED",
		},
		{
			name: "urls without credentials are unchanged",
			in:   "http://example.com/a.mkv?b=1&a=2",
			want: "http://example.com/a.mkv?b=1&a=2",
		},
		{
			name: "file paths are unchanged",
			in:   "/anime/show?token=x.mkv",
			want: "/anime/show?token=x.mkv",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, RedactURLSecrets(tt.in))
		})
	}
}
