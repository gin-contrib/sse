// Copyright 2014 Manu Martinez-Almeida.  All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package sse

import (
	"bytes"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDecodeSingle1(t *testing.T) {
	events, err := Decode(bytes.NewBufferString(
		`data: this is a text
event: message
fake:
id: 123456789010
: we can append data
: and multiple comments should not break it
data: a very nice one`,
	))

	require.NoError(t, err)
	assert.Len(t, events, 1)
	assert.Equal(t, "message", events[0].Event)
	assert.Equal(t, "123456789010", events[0].Id)
}

func TestDecodeSingle2(t *testing.T) {
	events, err := Decode(bytes.NewBufferString(
		`: starting with a comment
fake:

data:this is a \ntext
event:a message\n\n
fake
:and multiple comments\n should not break it\n\n
id:1234567890\n10
:we can append data
data:a very nice one\n!


`,
	))
	require.NoError(t, err)
	assert.Len(t, events, 1)
	assert.Equal(t, "a message\\n\\n", events[0].Event)
	assert.Equal(t, "1234567890\\n10", events[0].Id)
}

func TestDecodeSingle3(t *testing.T) {
	events, err := Decode(bytes.NewBufferString(
		`
id:123456ABCabc789010
event: message123
: we can append data
data:this is a text
data: a very nice one
data:
data
: ending with a comment`,
	))

	require.NoError(t, err)
	assert.Len(t, events, 1)
	assert.Equal(t, "message123", events[0].Event)
	assert.Equal(t, "123456ABCabc789010", events[0].Id)
}

func TestDecodeMulti1(t *testing.T) {
	events, err := Decode(bytes.NewBufferString(
		`
id:
event: weird event
data:this is a text
:data: this should NOT APER
data:  second line

: a comment
event: message
id:123
data:this is a text
:data: this should NOT APER
data:  second line


: a comment
event: message
id:123
data:this is a text
data:  second line

:hola

data

event:

id`,
	))
	require.NoError(t, err)
	assert.Len(t, events, 3)
	assert.Equal(t, "weird event", events[0].Event)
	assert.Empty(t, events[0].Id)
}

func TestDecodeW3C(t *testing.T) {
	events, err := Decode(bytes.NewBufferString(
		`data

data
data

data:
`,
	))
	require.NoError(t, err)
	assert.Len(t, events, 1)
}

func TestDecodeLineEndings(t *testing.T) {
	expected := []Event{
		{Event: "message", Id: "1", Data: "first\nline"},
		{Event: "update", Data: "second"},
	}
	for name, input := range map[string]string{
		"LF":    "id: 1\ndata: first\ndata: line\n\nevent: update\ndata: second\n\n",
		"CRLF":  "id: 1\r\ndata: first\r\ndata: line\r\n\r\nevent: update\r\ndata: second\r\n\r\n",
		"CR":    "id: 1\rdata: first\rdata: line\r\revent: update\rdata: second\r\r",
		"mixed": "id: 1\r\ndata: first\rdata: line\n\r\nevent: update\ndata: second\r\n\n",
		"BOM":   "\xEF\xBB\xBFid: 1\ndata: first\ndata: line\n\nevent: update\ndata: second\n\n",
	} {
		t.Run(name, func(t *testing.T) {
			events, err := Decode(bytes.NewBufferString(input))
			require.NoError(t, err)
			assert.Equal(t, expected, events)
		})
	}
}

func TestDecodeRetry(t *testing.T) {
	events, err := Decode(bytes.NewBufferString(
		"id: 7\nretry: 1500\ndata: a\n\nretry: 15x\ndata: b\n\n",
	))
	require.NoError(t, err)
	assert.Equal(t, []Event{
		{Event: "message", Id: "7", Retry: 1500, Data: "a"},
		{Event: "message", Data: "b"},
	}, events)
}
