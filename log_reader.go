package emberkv

import (
	"fmt"
	"io"
)

type logRecord struct {
	op, version byte
	key, value  []byte
	size        int64
}

// One validated decoder is shared by recovery and read-only inspection. Only
// missing bytes return UnexpectedEOF. Invalid bytes never become a tail repair.
func readLogRecord(r io.Reader) (logRecord, error) {
	var out logRecord
	var header [headerSize]byte
	n, err := io.ReadFull(r, header[:legacyHeaderSize])
	if invalid := validateHeaderPrefix(header[:n]); invalid != nil {
		return out, invalid
	}
	if err != nil {
		return out, err
	}
	size := legacyHeaderSize
	if header[4] == versionByte {
		size = headerSize
		if _, err = io.ReadFull(r, header[legacyHeaderSize:]); err != nil {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return out, err
		}
	}
	op, kl, vl, checksum, err := parseHeader(header[:size])
	if err != nil {
		return out, err
	}
	payload := make([]byte, int(kl)+int(vl))
	if _, err = io.ReadFull(r, payload); err != nil {
		if err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		return out, err
	}
	if recordChecksum(header[:size], payload) != checksum {
		return out, fmt.Errorf("%w: checksum mismatch", ErrInvalidRecord)
	}
	return logRecord{op, header[4], payload[:kl], payload[kl:], int64(size + len(payload))}, nil
}
