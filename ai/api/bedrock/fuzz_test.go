package bedrock

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"hash/crc32"
	"io"
	"testing"
)

// eventStreamFrame frames headers and payload with valid checksums, so the
// fuzzer reaches the header and payload decoding behind them.
func eventStreamFrame(headers, payload []byte) []byte {
	frame := binary.BigEndian.AppendUint32(nil, uint32(16+len(headers)+len(payload)))
	frame = binary.BigEndian.AppendUint32(frame, uint32(len(headers)))
	frame = binary.BigEndian.AppendUint32(frame, crc32.ChecksumIEEE(frame))
	frame = append(append(frame, headers...), payload...)
	return binary.BigEndian.AppendUint32(frame, crc32.ChecksumIEEE(frame))
}

func eventStreamHeader(name, value string) []byte {
	header := append([]byte{byte(len(name))}, name...)
	header = append(header, 7)
	header = binary.BigEndian.AppendUint16(header, uint16(len(value)))
	return append(header, value...)
}

func FuzzEventStreamMessages(f *testing.F) {
	event := append(eventStreamHeader(":message-type", "event"), eventStreamHeader(":event-type", "contentBlockDelta")...)
	f.Add(event, []byte(`{"contentBlockIndex":0,"delta":{"text":"hi","toolUse":{"input":"{"}}}`), []byte{})
	f.Add(append(eventStreamHeader(":message-type", "exception"), eventStreamHeader(":exception-type", "throttlingException")...), []byte(`{"message":"slow down"}`), []byte{0, 0, 0, 16})
	f.Add([]byte{3, 'a', 'b', 'c', 6, 0, 2, 1, 2, 1, 'x', 9}, []byte(`{}`), []byte{0xff, 0xff, 0xff, 0xff, 0, 0, 0, 0})
	f.Fuzz(func(t *testing.T, headers, payload, tail []byte) {
		stream := append(eventStreamFrame(headers, payload), tail...)
		for _, body := range [][]byte{stream, tail, append(eventStreamFrame(headers, payload), stream...)} {
			reader := &response{body: io.NopCloser(bytes.NewReader(body)), reader: bufio.NewReader(bytes.NewReader(body))}
			for range len(body)/16 + 2 {
				if _, ok := reader.Next(context.Background()); !ok {
					break
				}
			}
			if _, ok := reader.Next(context.Background()); ok {
				t.Fatalf("a %d-byte stream yields more than %d messages", len(body), len(body)/16+2)
			}
		}
	})
}
