package sse

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func FuzzEncodeEscaping(f *testing.F) {
	for _, s := range []string{"", "a", "\n", "\r", "\r\n", "\na\n", "a\r\nb", "é\n€"} {
		f.Add(s)
	}
	// breaks around the 8-byte words and the long-line bulk copy
	for _, n := range []int{7, 8, 9, 31, 32, 33, 300} {
		a := strings.Repeat("a", n)
		f.Add(a + "\n" + a + "\r" + a)
	}
	field := strings.NewReplacer("\n", "\\n", "\r", "\\r")
	data := strings.NewReplacer("\n", "\ndata:", "\r", "\\r")

	f.Fuzz(func(t *testing.T, s string) {
		want := "data:" + data.Replace(s) + "\n\n"
		if s != "" {
			want = "id:" + field.Replace(s) + "\nevent:" + field.Replace(s) + "\n" + want
		}
		for _, value := range []any{s, []byte(s)} {
			event := Event{Id: s, Event: s, Data: value}

			direct := new(bytes.Buffer)
			require.NoError(t, Encode(direct, event))
			assert.Equal(t, want, direct.String())

			// hide WriteString to go through stringWrapper
			wrapped := new(bytes.Buffer)
			require.NoError(t, Encode(struct{ io.Writer }{wrapped}, event))
			assert.Equal(t, want, wrapped.String())
		}
	})
}
