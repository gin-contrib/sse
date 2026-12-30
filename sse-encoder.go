// Copyright 2014 Manu Martinez-Almeida.  All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package sse

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math/bits"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unsafe"
)

// Server-Sent Events
// W3C Working Draft 29 October 2009
// http://www.w3.org/TR/2009/WD-eventsource-20091029/

const ContentType = "text/event-stream;charset=utf-8"

var (
	contentType = []string{ContentType}
	noCache     = []string{"no-cache"}
)

type Event struct {
	Event string
	Id    string //nolint:staticcheck // ST1003: public API field Id kept for backward compatibility
	Retry uint
	Data  any
}

func Encode(writer io.Writer, event Event) error {
	w := checkWriter(writer)
	writeID(w, event.Id)
	writeEvent(w, event.Event)
	writeRetry(w, event.Retry)
	return writeData(w, event.Data)
}

func writeID(w stringWriter, id string) {
	if len(id) > 0 {
		_, _ = w.WriteString("id:")
		writeEscaped(w, id, `\n`)
		_, _ = w.WriteString("\n")
	}
}

func writeEvent(w stringWriter, event string) {
	if len(event) > 0 {
		_, _ = w.WriteString("event:")
		writeEscaped(w, event, `\n`)
		_, _ = w.WriteString("\n")
	}
}

func writeRetry(w stringWriter, retry uint) {
	if retry > 0 {
		_, _ = w.WriteString("retry:")
		_, _ = w.WriteString(strconv.FormatUint(uint64(retry), 10))
		_, _ = w.WriteString("\n")
	}
}

func writeData(w stringWriter, data any) error {
	_, _ = w.WriteString("data:")

	switch data := data.(type) {
	case string:
		writeEscaped(w, data, "\ndata:")
		_, _ = w.WriteString("\n\n")
		return nil
	case []byte:
		if bytes.IndexByte(data, '\n') < 0 && bytes.IndexByte(data, '\r') < 0 {
			_, _ = w.Write(data)
		} else {
			// No copy: writeEscaped only reads the string and never hands
			// any part of it to w.
			writeEscaped(w, unsafe.String(unsafe.SliceData(data), len(data)), "\ndata:")
		}
		_, _ = w.WriteString("\n\n")
		return nil
	}

	switch kindOfData(data) { //nolint:exhaustive // remaining kinds need no special encoding
	case reflect.Struct, reflect.Slice, reflect.Map:
		err := json.NewEncoder(w).Encode(data)
		if err != nil {
			return err
		}
		_, _ = w.WriteString("\n")
	default:
		writeEscaped(w, fmt.Sprint(data), "\ndata:")
		_, _ = w.WriteString("\n\n")
	}
	return nil
}

func (r Event) Render(w http.ResponseWriter) error {
	r.WriteContentType(w)
	return Encode(w, r)
}

func (r Event) WriteContentType(w http.ResponseWriter) {
	header := w.Header()
	header["Content-Type"] = contentType

	if _, exist := header["Cache-Control"]; !exist {
		header["Cache-Control"] = noCache
	}
}

func kindOfData(data any) reflect.Kind {
	value := reflect.ValueOf(data)
	valueType := value.Kind()
	if valueType == reflect.Pointer {
		valueType = value.Elem().Kind()
	}
	return valueType
}

const (
	lows        = 0x0101010101010101
	highs       = 0x8080808080808080
	cleanWords  = 4       // words without a break before switching to IndexByte
	maxPooledSz = 1 << 16 // larger buffers are left to the GC
)

var escapePool = sync.Pool{New: func() any { return new([]byte) }}

// breakMask sets the high bit of the first byte of x that is LF or CR (bytes
// above it may be flagged too). It returns 0 if there is none.
func breakMask(x uint64) uint64 {
	lf, cr := x^(lows*'\n'), x^(lows*'\r')
	return ((lf - lows) &^ lf & highs) | ((cr - lows) &^ cr & highs)
}

func load64(s string) uint64 {
	_ = s[7]
	return uint64(s[0]) | uint64(s[1])<<8 | uint64(s[2])<<16 | uint64(s[3])<<24 |
		uint64(s[4])<<32 | uint64(s[5])<<40 | uint64(s[6])<<48 | uint64(s[7])<<56
}

// writeEscaped writes s with each LF replaced by newline and each CR by a
// literal \r. A value that needs escaping is built in a pooled buffer and
// written with a single call. No part of s itself is passed to w in that case.
func writeEscaped(w stringWriter, s, newline string) {
	if strings.IndexByte(s, '\n') < 0 && strings.IndexByte(s, '\r') < 0 {
		_, _ = w.WriteString(s)
		return
	}

	bp := escapePool.Get().(*[]byte)
	buf := slices.Grow((*bp)[:0], len(s)+len(s)/4)

	i, clean := 0, 0
	for i+8 <= len(s) {
		x := load64(s[i:])
		// Always store 8 bytes, then keep only those before the break.
		buf = binary.LittleEndian.AppendUint64(buf, x)
		m := breakMask(x)
		if m == 0 {
			i += 8
			if clean++; clean == cleanWords {
				// Long line: copy the rest of it in bulk.
				rest := s[i:]
				if lf := strings.IndexByte(rest, '\n'); lf >= 0 {
					rest = rest[:lf]
				}
				// Bounded so that many CRs in a long line stay linear.
				rest = rest[:min(len(rest), 256)]
				if cr := strings.IndexByte(rest, '\r'); cr >= 0 {
					rest = rest[:cr]
				}
				buf = append(buf, rest...)
				i += len(rest)
				clean = 0
			}
			continue
		}
		n := bits.TrailingZeros64(m) / 8
		buf = buf[:len(buf)-8+n]
		i += n
		if s[i] == '\n' {
			buf = append(buf, newline...)
		} else {
			buf = append(buf, '\\', 'r')
		}
		i++
		clean = 0
	}
	for ; i < len(s); i++ {
		switch c := s[i]; c {
		case '\n':
			buf = append(buf, newline...)
		case '\r':
			buf = append(buf, '\\', 'r')
		default:
			buf = append(buf, c)
		}
	}
	_, _ = w.Write(buf) // io.Writer must not retain buf

	if cap(buf) <= maxPooledSz {
		*bp = buf
		escapePool.Put(bp)
	}
}
