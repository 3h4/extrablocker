package resolver

// Just enough of the DNS wire format: read the question of a query, build the few
// answers the resolver gives itself, and check that an upstream reply belongs to the
// query. Everything else is relayed byte for byte.

import (
	"encoding/binary"
	"errors"
	"strings"
)

const (
	headerLen = 12

	typeA    = 1
	typeAAAA = 28
	classIN  = 1

	rcodeNoError  = 0
	rcodeFormErr  = 1
	rcodeServFail = 2
	rcodeNXDomain = 3
	rcodeNotImp   = 4
	rcodeRefused  = 5
)

var errMalformed = errors.New("malformed DNS message")

// Question is the first (and in practice only) question of a query.
type Question struct {
	Name  string // lower case, no trailing dot, "" for the root
	Type  uint16
	Class uint16
	End   int // offset just after the question section
}

func id(msg []byte) uint16 { return binary.BigEndian.Uint16(msg[0:2]) }

func isResponse(msg []byte) bool { return msg[2]&0x80 != 0 }

func opcode(msg []byte) int { return int(msg[2]>>3) & 0x0f }

func rcode(msg []byte) int { return int(msg[3] & 0x0f) }

// ParseQuestion reads the header and the question of a query. Compression pointers
// are refused: the question is the first name in a message, so a pointer there can
// only be broken or hostile.
func ParseQuestion(msg []byte) (Question, error) {
	if len(msg) < headerLen {
		return Question{}, errMalformed
	}
	if binary.BigEndian.Uint16(msg[4:6]) != 1 {
		return Question{}, errMalformed
	}
	var b strings.Builder
	off := headerLen
	for {
		if off >= len(msg) {
			return Question{}, errMalformed
		}
		n := int(msg[off])
		off++
		if n == 0 {
			break
		}
		if n&0xc0 != 0 || off+n > len(msg) {
			return Question{}, errMalformed
		}
		if b.Len() > 0 {
			b.WriteByte('.')
		}
		for _, c := range msg[off : off+n] {
			if c >= 'A' && c <= 'Z' {
				c += 'a' - 'A'
			}
			// A dot inside a label would read as two labels here. Such a name cannot
			// be a real site, so it is refused rather than matched wrongly.
			if c == '.' {
				return Question{}, errMalformed
			}
			b.WriteByte(c)
		}
		off += n
		if b.Len() > 255 {
			return Question{}, errMalformed
		}
	}
	if off+4 > len(msg) {
		return Question{}, errMalformed
	}
	return Question{
		Name:  b.String(),
		Type:  binary.BigEndian.Uint16(msg[off : off+2]),
		Class: binary.BigEndian.Uint16(msg[off+2 : off+4]),
		End:   off + 4,
	}, nil
}

// Reply builds an answer of our own to query: the same id and question, the given
// rcode, and optionally one A record (for the health check).
func Reply(query []byte, q Question, code int, a []byte) []byte {
	out := make([]byte, 0, q.End+16)
	out = append(out, query[0], query[1])
	// QR=1, keep opcode and RD, AA=0, TC=0. RA=1, rcode.
	out = append(out, 0x80|(query[2]&0x79), 0x80|byte(code&0x0f))
	ancount := 0
	if a != nil {
		ancount = 1
	}
	out = binary.BigEndian.AppendUint16(out, 1)
	out = binary.BigEndian.AppendUint16(out, uint16(ancount))
	out = binary.BigEndian.AppendUint16(out, 0)
	out = binary.BigEndian.AppendUint16(out, 0)
	out = append(out, query[headerLen:q.End]...)
	if a != nil {
		out = append(out, 0xc0, headerLen) // pointer to the question name
		out = binary.BigEndian.AppendUint16(out, typeA)
		out = binary.BigEndian.AppendUint16(out, classIN)
		out = binary.BigEndian.AppendUint32(out, 0) // never cached
		out = binary.BigEndian.AppendUint16(out, uint16(len(a)))
		out = append(out, a...)
	}
	return out
}

// HeaderOnlyReply answers a message whose question could not be read.
func HeaderOnlyReply(query []byte, code int) []byte {
	out := []byte{query[0], query[1], 0x80 | (query[2] & 0x79), 0x80 | byte(code&0x0f), 0, 0, 0, 0, 0, 0, 0, 0}
	return out
}

// Matches reports whether resp is a reply to query: same id, a response, and the same
// question (letter case aside, since upstreams may echo it differently).
func Matches(query []byte, q Question, resp []byte) bool {
	if len(resp) < headerLen || id(resp) != id(query) || !isResponse(resp) {
		return false
	}
	if binary.BigEndian.Uint16(resp[4:6]) != 1 || len(resp) < q.End {
		return false
	}
	for i := headerLen; i < q.End; i++ {
		a, b := query[i], resp[i]
		if a >= 'A' && a <= 'Z' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		if a != b {
			return false
		}
	}
	return true
}

// BuildQuery makes a query, for the health check and tests.
func BuildQuery(qid uint16, name string, qtype uint16) []byte {
	out := []byte{byte(qid >> 8), byte(qid), 0x01, 0x00, 0, 1, 0, 0, 0, 0, 0, 0}
	if name != "" {
		for _, label := range strings.Split(strings.TrimSuffix(name, "."), ".") {
			out = append(out, byte(len(label)))
			out = append(out, label...)
		}
	}
	out = append(out, 0)
	out = binary.BigEndian.AppendUint16(out, qtype)
	out = binary.BigEndian.AppendUint16(out, classIN)
	return out
}

// FirstA returns the first A record of a reply, for the health check and tests.
func FirstA(resp []byte) ([]byte, bool) {
	if len(resp) < headerLen {
		return nil, false
	}
	qd := int(binary.BigEndian.Uint16(resp[4:6]))
	an := int(binary.BigEndian.Uint16(resp[6:8]))
	off := headerLen
	for i := 0; i < qd; i++ {
		var ok bool
		if off, ok = skipName(resp, off); !ok || off+4 > len(resp) {
			return nil, false
		}
		off += 4
	}
	for i := 0; i < an; i++ {
		var ok bool
		if off, ok = skipName(resp, off); !ok || off+10 > len(resp) {
			return nil, false
		}
		t := binary.BigEndian.Uint16(resp[off : off+2])
		n := int(binary.BigEndian.Uint16(resp[off+8 : off+10]))
		off += 10
		if off+n > len(resp) {
			return nil, false
		}
		if t == typeA && n == 4 {
			return resp[off : off+4], true
		}
		off += n
	}
	return nil, false
}

func skipName(msg []byte, off int) (int, bool) {
	for {
		if off >= len(msg) {
			return 0, false
		}
		n := int(msg[off])
		switch {
		case n == 0:
			return off + 1, true
		case n&0xc0 == 0xc0:
			return off + 2, off+2 <= len(msg)
		case n&0xc0 != 0:
			return 0, false
		}
		off += 1 + n
	}
}
