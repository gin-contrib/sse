// Copyright 2014 Manu Martinez-Almeida.  All rights reserved.
// Use of this source code is governed by a MIT style
// license that can be found in the LICENSE file.

package sse

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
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
		if strings.IndexByte(data, '\n') < 0 && strings.IndexByte(data, '\r') < 0 {
			_, _ = w.WriteString(data)
		} else {
			writeEscaped(w, data, "\ndata:")
		}
		_, _ = w.WriteString("\n\n")
		return nil
	case []byte:
		if bytes.IndexByte(data, '\n') < 0 && bytes.IndexByte(data, '\r') < 0 {
			_, _ = w.Write(data)
		} else {
			writeEscaped(w, data, "\ndata:")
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

// writeEscaped writes s with each LF replaced by newline and each CR by a
// literal \r. It does not allocate if w implements io.StringWriter natively.
func writeEscaped[T string | []byte](w stringWriter, s T, newline string) {
	// stringWrapper copies every string it is given: build the whole value
	// once instead of paying one allocation per line.
	_, wrapped := w.(stringWrapper)
	var buf []byte

	start := 0
	for i := 0; i < len(s); i++ {
		var repl string
		switch s[i] {
		case '\n':
			repl = newline
		case '\r':
			repl = `\r`
		default:
			continue
		}
		if wrapped {
			if buf == nil {
				buf = make([]byte, 0, len(s)+len(s)/4+len(newline))
			}
			buf = append(append(buf, s[start:i]...), repl...)
		} else {
			writeSegment(w, s[start:i])
			_, _ = w.WriteString(repl)
		}
		start = i + 1
	}

	if buf != nil {
		_, _ = w.Write(append(buf, s[start:]...))
		return
	}
	writeSegment(w, s[start:])
}

func writeSegment[T string | []byte](w stringWriter, s T) {
	switch v := any(s).(type) {
	case string:
		_, _ = w.WriteString(v)
	case []byte:
		_, _ = w.Write(v)
	}
}
