package protocol

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"unicode/utf8"
)

var ErrFrame = errors.New("invalid or oversized protocol frame")

func ReadFrame(r io.Reader, limit uint32) ([]byte, error) {
	var header [4]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	n := binary.LittleEndian.Uint32(header[:])
	if n == 0 || n > limit {
		return nil, ErrFrame
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	if !utf8.Valid(body) {
		return nil, ErrFrame
	}
	return body, nil
}

func WriteFrame(w io.Writer, value any, limit uint32) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(body) == 0 || uint64(len(body)) > uint64(limit) {
		return ErrFrame
	}
	var header [4]byte
	binary.LittleEndian.PutUint32(header[:], uint32(len(body)))
	if err := writeAll(w, header[:]); err != nil {
		return err
	}
	return writeAll(w, body)
}

func writeAll(w io.Writer, p []byte) error {
	for len(p) > 0 {
		n, err := w.Write(p)
		if err != nil {
			return err
		}
		if n <= 0 {
			return io.ErrShortWrite
		}
		p = p[n:]
	}
	return nil
}

func DecodeRequest(body []byte) (Request, error) {
	var request Request
	decoder := json.NewDecoder(bytes.NewReader(body))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return request, errors.New("malformed request")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return request, errors.New("trailing request data")
	}
	if request.V != Version {
		return request, errors.New("unsupported protocol version")
	}
	if len(request.ID) < 1 || len(request.ID) > 128 || len(request.ClientID) < 1 || len(request.ClientID) > 128 {
		return request, errors.New("invalid request identity")
	}
	if request.Type != "poll" && request.Type != "sources" && request.Type != "heartbeat" && request.Type != "result" {
		return request, errors.New("unknown request type")
	}
	if request.BrowserID != "" && (len(request.BrowserID) < 16 || len(request.BrowserID) > 128) {
		return request, errors.New("invalid browser installation identity")
	}
	if request.SupportsSections && (request.Type != "poll" || request.Origins == nil || request.BrowserID == "") {
		return request, errors.New("section support requires a poll with explicit site grants and browser identity")
	}
	if request.Origins != nil {
		if request.Type != "poll" || len(request.Origins) > 100 {
			return request, errors.New("invalid browser site permissions")
		}
		for _, origin := range request.Origins {
			if len(origin) == 0 || len(origin) > 260 {
				return request, errors.New("invalid browser site permission")
			}
		}
	}
	if request.Type == "result" && (request.Result == nil || len(request.JobID) == 0 || len(request.JobID) > 128 || len(request.LeaseToken) == 0 || len(request.LeaseToken) > 128) {
		return request, errors.New("invalid result envelope")
	}
	return request, nil
}

func Error(id, message string) Response {
	return Response{V: Version, ID: id, Type: "error", Error: message, RetryAfterMS: 5000}
}
