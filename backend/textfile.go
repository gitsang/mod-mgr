package main

import (
	"bytes"
	"os"
	"strings"
	"unicode/utf16"
)

// TextFile 记住原始编码与换行，保证写回时不破坏文件格式。
// 巫师3 的 .ws 脚本常见 UTF-8 / UTF-16LE(可带或不带 BOM)，改写时必须原样保留。
type TextFile struct {
	Encoding string // utf8 | utf8bom | utf16le | utf16le_nobom | utf16be
	Text     string
	CRLF     bool
}

func looksUTF16(b []byte) bool {
	n := len(b)
	if n < 4 || n%2 != 0 {
		return false
	}
	if n > 512 {
		n = 512
	}
	zeroOdd, zeroEven := 0, 0
	pairs := n / 2
	for i := 0; i < pairs; i++ {
		if b[2*i+1] == 0 {
			zeroOdd++
		}
		if b[2*i] == 0 {
			zeroEven++
		}
	}
	// 英文脚本的 UTF-16LE：奇数位大量为 0，偶数位基本不为 0
	return zeroOdd > pairs/3 && zeroEven < pairs/10
}

func decodeUTF16(b []byte, le bool, tf *TextFile) *TextFile {
	u := make([]uint16, 0, len(b)/2)
	for i := 0; i+1 < len(b); i += 2 {
		var v uint16
		if le {
			v = uint16(b[i]) | uint16(b[i+1])<<8
		} else {
			v = uint16(b[i])<<8 | uint16(b[i+1])
		}
		u = append(u, v)
	}
	tf.Text = string(utf16.Decode(u))
	tf.CRLF = bytes.Contains([]byte(tf.Text), []byte("\r\n"))
	return tf
}

func decodeText(b []byte) *TextFile {
	tf := &TextFile{Encoding: "utf8"}
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		tf.Encoding = "utf8bom"
		b = b[3:]
	} else if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		tf.Encoding = "utf16le"
		return decodeUTF16(b[2:], true, tf)
	} else if len(b) >= 2 && b[0] == 0xFE && b[1] == 0xFF {
		tf.Encoding = "utf16be"
		return decodeUTF16(b[2:], false, tf)
	} else if looksUTF16(b) {
		tf.Encoding = "utf16le_nobom"
		return decodeUTF16(b, true, tf)
	}
	tf.Text = string(b)
	tf.CRLF = bytes.Contains(b, []byte("\r\n"))
	return tf
}

func (t *TextFile) encode() []byte {
	s := t.Text
	if t.CRLF {
		s = normalizeCRLF(s)
	} else {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	switch t.Encoding {
	case "utf8bom":
		return append([]byte{0xEF, 0xBB, 0xBF}, []byte(s)...)
	case "utf16le", "utf16le_nobom":
		out := []byte{}
		if t.Encoding == "utf16le" {
			out = append(out, 0xFF, 0xFE)
		}
		for _, r := range utf16.Encode([]rune(s)) {
			out = append(out, byte(r), byte(r>>8))
		}
		return out
	case "utf16be":
		out := []byte{0xFE, 0xFF}
		for _, r := range utf16.Encode([]rune(s)) {
			out = append(out, byte(r>>8), byte(r))
		}
		return out
	default:
		return []byte(s)
	}
}

func normalizeCRLF(s string) string {
	out := make([]byte, 0, len(s)+64)
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' && (i == 0 || s[i-1] != '\r') {
			out = append(out, '\r')
		}
		out = append(out, s[i])
	}
	return string(out)
}

func readTextFile(path string) (*TextFile, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decodeText(b), nil
}

func (t *TextFile) write(path string) error {
	return os.WriteFile(path, t.encode(), 0o644)
}
