//go:build bloodfilter && cgo

package app

/*
#include <stdint.h>
#include <stddef.h>
extern int32_t wpsb_filter(uint64_t, const void *, size_t);
*/
import "C"

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"runtime/cgo"
	"strconv"
	"strings"
	"unsafe"
)

// Test adapter only. The standalone Blood executable does not link Go.
// Reuse the Go fixtures to exercise the exact native SQL implementation.
type bloodFilter struct {
	settings []byte
}

func newPseudonymizeFilter(spec pseudonymizeSpec, prefix string, dumps int) (*bloodFilter, error) {
	rules := make([]map[string]any, 0, len(spec.projectRules))
	for _, rule := range spec.projectRules {
		rules = append(rules, map[string]any{
			"table": rule.Table, "columns": rule.Columns, "user_column": rule.UserColumn, "drop": rule.Drop,
		})
	}
	ids := make([]string, len(spec.KeepUserIDs))
	for i, id := range spec.KeepUserIDs {
		ids[i] = strconv.Itoa(id)
	}
	settings, err := json.Marshal(map[string]any{
		"prefix": prefix, "dumps": max(1, dumps),
		"config": map[string]any{
			"values": map[string]string{
				"pseudonymize_email_domain":  spec.EmailDomain,
				"pseudonymize_keep_user_ids": strings.Join(ids, ","),
				"pseudonymize_keep_text":     strings.Join(spec.KeepText, ","),
				"pseudonymize_keep_fields":   spec.keepFields,
			},
			"rules": rules,
		},
	})
	if err != nil {
		return nil, err
	}
	return &bloodFilter{settings: settings}, nil
}

type filterStream struct {
	ctx    context.Context
	src    io.Reader
	dst    io.Writer
	report map[string]pseudonymizeTableReport
	err    error
	eof    bool
}

func (f *bloodFilter) run(ctx context.Context, input io.Reader, output io.Writer) (map[string]pseudonymizeTableReport, error) {
	stream := &filterStream{ctx: ctx, src: input, dst: output}
	handle := cgo.NewHandle(stream)
	defer handle.Delete()
	ok := C.wpsb_filter(C.uint64_t(handle), unsafe.Pointer(unsafe.SliceData(f.settings)), C.size_t(len(f.settings)))
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if stream.err != nil {
		return nil, stream.err
	}
	if ok != 1 || stream.report == nil || !stream.eof {
		return nil, errors.New("pseudonymization did not complete")
	}
	return stream.report, nil
}

//export wpsb_filter_read
func wpsb_filter_read(h C.uint64_t, data unsafe.Pointer, length C.size_t) C.int64_t {
	s := cgo.Handle(h).Value().(*filterStream)
	if s.err != nil || s.ctx.Err() != nil {
		return -1
	}
	if s.eof {
		return 0
	}
	buf := unsafe.Slice((*byte)(data), int(length))
	for {
		n, err := s.src.Read(buf)
		if err == io.EOF {
			s.eof = true
		} else if err != nil {
			s.err = fmt.Errorf("reading the database export failed: %w", err)
			return -1
		}
		if s.ctx.Err() != nil {
			return -1
		}
		if n > 0 || s.eof {
			return C.int64_t(n)
		}
	}
}

//export wpsb_filter_send
func wpsb_filter_send(h C.uint64_t, kind C.int32_t, data unsafe.Pointer, length C.size_t) C.int32_t {
	s := cgo.Handle(h).Value().(*filterStream)
	if s.err != nil || s.ctx.Err() != nil {
		return 0
	}
	buf := unsafe.Slice((*byte)(data), int(length))
	switch kind {
	case 0:
		n, err := s.dst.Write(buf)
		if err == nil && n != len(buf) {
			err = io.ErrShortWrite
		}
		if err != nil {
			s.err = fmt.Errorf("writing the pseudonymized export failed: %w", err)
		}
	case 1:
		if json.Unmarshal(buf, &s.report) != nil {
			s.err = errors.New("invalid pseudonymization report")
		}
	case 2:
		s.err = errors.New(string(buf))
	default:
		s.err = errors.New("invalid filter output")
	}
	if s.err != nil {
		return 0
	}
	return 1
}
