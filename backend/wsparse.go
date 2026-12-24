package main

import (
	"regexp"
	"strings"
)

// WitcherScript (.ws) 解析：只做「类 / 函数 / 类级变量」的定位，够用于
// 过期覆盖检测与自动修补，不追求完整语法树。

type ClassBlock struct {
	Name      string
	DeclStart int // class 声明行起点
	BodyStart int // 紧跟 '{' 之后
	BodyEnd   int // 匹配 '}' 的下标
	Indent    string
}

type FuncDef struct {
	Name      string
	Class     string
	Start     int // 定义行起点（含缩进）
	End       int // 函数块终点（'}' 或 ';' 之后）
	Line      int
	Signature string
	Block     string
}

type VarDef struct {
	Name  string
	Class string
	Start int
	End   int // 含行尾换行
	Line  int
	Block string
}

type ParsedScript struct {
	Text    string
	Classes []ClassBlock
	Funcs   []FuncDef
	Vars    []VarDef
}

var (
	classRe = regexp.MustCompile(`(?im)^([ \t]*)(?:statemachine[ \t]+)?(?:abstract[ \t]+)?(?:import[ \t]+)?(?:final[ \t]+)?(?:sealed[ \t]+)?class[ \t]+([A-Za-z_]\w*)`)
	funcRe  = regexp.MustCompile(`(?m)^([ \t]*)((?:[A-Za-z_]+[ \t]+)*)function[ \t]+([A-Za-z_]\w*)[ \t]*\(`)
	varRe   = regexp.MustCompile(`(?m)^([ \t]*)((?:[A-Za-z_]+[ \t]*)*?)var[ \t]+([A-Za-z_][\w \t,]*?)[ \t]*:`)
)

// matchBrace 从 openIdx（'{' 的下标）开始，返回匹配 '}' 的下标；找不到返回 -1。
// 会跳过 // 行注释、/* */ 块注释与字符串字面量。
func matchBrace(s string, openIdx int) int {
	depth := 0
	i := openIdx
	for i < len(s) {
		c := s[i]
		switch {
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i += 2
			continue
		case c == '"' || c == '\'':
			q := c
			i++
			for i < len(s) {
				if s[i] == '\\' {
					i += 2
					continue
				}
				if s[i] == q || s[i] == '\n' {
					i++
					break
				}
				i++
			}
			continue
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return -1
}

// blockEnd 从 from 起找到函数体：遇到 '{' 则取匹配 '}' 之后，遇到 ';' 则取其后。
func blockEnd(s string, from int) int {
	i := from
	for i < len(s) {
		c := s[i]
		switch {
		case c == '/' && i+1 < len(s) && s[i+1] == '/':
			for i < len(s) && s[i] != '\n' {
				i++
			}
			continue
		case c == '/' && i+1 < len(s) && s[i+1] == '*':
			i += 2
			for i+1 < len(s) && !(s[i] == '*' && s[i+1] == '/') {
				i++
			}
			i += 2
			continue
		case c == '"' || c == '\'':
			q := c
			i++
			for i < len(s) {
				if s[i] == '\\' {
					i += 2
					continue
				}
				if s[i] == q || s[i] == '\n' {
					i++
					break
				}
				i++
			}
			continue
		case c == '{':
			if e := matchBrace(s, i); e >= 0 {
				return e + 1
			}
			return len(s)
		case c == ';':
			return i + 1
		}
		i++
	}
	return len(s)
}

func lineOf(s string, idx int) int {
	return 1 + strings.Count(s[:idx], "\n")
}

func lineStart(s string, idx int) int {
	if idx > len(s) {
		idx = len(s)
	}
	for i := idx - 1; i >= 0; i-- {
		if s[i] == '\n' {
			return i + 1
		}
	}
	return 0
}

func lineEndWithNewline(s string, idx int) int {
	for i := idx; i < len(s); i++ {
		if s[i] == '\n' {
			return i + 1
		}
	}
	return len(s)
}

func isCommentLine(s string, idx int) bool {
	ls := lineStart(s, idx)
	trimmed := strings.TrimLeft(s[ls:], " \t")
	return strings.HasPrefix(trimmed, "//")
}

func parseScript(text string) *ParsedScript {
	p := &ParsedScript{Text: text}

	// 1) 类块
	for _, m := range classRe.FindAllStringSubmatchIndex(text, -1) {
		declStart, declEnd := m[0], m[1]
		indent := text[m[2]:m[3]]
		name := text[m[4]:m[5]]
		// 找 '{'
		open := -1
		for i := declEnd; i < len(text); i++ {
			if text[i] == ';' {
				break
			}
			if text[i] == '{' {
				open = i
				break
			}
			if text[i] == '/' && i+1 < len(text) && text[i+1] == '/' {
				for i < len(text) && text[i] != '\n' {
					i++
				}
			}
		}
		if open < 0 {
			continue
		}
		closeIdx := matchBrace(text, open)
		if closeIdx < 0 {
			continue
		}
		p.Classes = append(p.Classes, ClassBlock{
			Name: name, DeclStart: declStart, BodyStart: open + 1, BodyEnd: closeIdx, Indent: indent,
		})
	}

	classOf := func(idx int) string {
		for _, c := range p.Classes {
			if idx >= c.BodyStart && idx < c.BodyEnd {
				return c.Name
			}
		}
		return ""
	}

	// 2) 函数
	for _, m := range funcRe.FindAllStringSubmatchIndex(text, -1) {
		start, end := m[0], m[1]
		if isCommentLine(text, start) {
			continue
		}
		name := text[m[6]:m[7]]
		be := blockEnd(text, end)
		sigEnd := be
		if sigEnd > start {
			sigEnd = start + strings.Index(text[start:be], "\n")
			if sigEnd < start {
				sigEnd = be
			}
		}
		p.Funcs = append(p.Funcs, FuncDef{
			Name:      name,
			Class:     classOf(start),
			Start:     start,
			End:       be,
			Line:      lineOf(text, start),
			Signature: strings.TrimSpace(text[start:sigEnd]),
			Block:     text[start:be],
		})
	}

	// 3) 类级变量（排除函数体内的局部变量）
	inFunc := func(idx int) bool {
		for _, f := range p.Funcs {
			if idx >= f.Start && idx < f.End {
				return true
			}
		}
		return false
	}
	for _, m := range varRe.FindAllStringSubmatchIndex(text, -1) {
		start := m[0]
		if isCommentLine(text, start) || inFunc(start) {
			continue
		}
		namesRaw := text[m[6]:m[7]]
		ve := lineEndWithNewline(text, m[1])
		block := text[start:ve]
		for _, raw := range strings.Split(namesRaw, ",") {
			nm := strings.TrimSpace(raw)
			if nm == "" {
				continue
			}
			p.Vars = append(p.Vars, VarDef{
				Name: nm, Class: classOf(start), Start: start, End: ve,
				Line: lineOf(text, start), Block: block,
			})
		}
	}
	return p
}

func (p *ParsedScript) funcMap() map[string]FuncDef {
	out := map[string]FuncDef{}
	for _, f := range p.Funcs {
		if _, ok := out[f.Name]; !ok {
			out[f.Name] = f
		}
	}
	return out
}

func (p *ParsedScript) varMap() map[string]VarDef {
	out := map[string]VarDef{}
	for _, v := range p.Vars {
		if _, ok := out[v.Name]; !ok {
			out[v.Name] = v
		}
	}
	return out
}

func (p *ParsedScript) class(name string) *ClassBlock {
	for i := range p.Classes {
		if p.Classes[i].Name == name {
			return &p.Classes[i]
		}
	}
	return nil
}

// reindent 把 src 块按 toIndent 重新缩进（先剥掉 fromIndent，再统一加上 toIndent）。
func reindent(block, fromIndent, toIndent string) string {
	lines := strings.Split(strings.ReplaceAll(block, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, ln := range lines {
		trimmed := strings.TrimRight(ln, " \t")
		if strings.TrimSpace(trimmed) == "" {
			out = append(out, "")
			continue
		}
		if fromIndent != "" && strings.HasPrefix(trimmed, fromIndent) {
			trimmed = trimmed[len(fromIndent):]
		} else {
			trimmed = strings.TrimLeft(trimmed, " \t")
		}
		out = append(out, toIndent+trimmed)
	}
	return strings.Join(out, "\n")
}

// indentOfBlock 返回块首行的缩进。
func indentOfBlock(block string) string {
	for i := 0; i < len(block); i++ {
		if block[i] != ' ' && block[i] != '\t' {
			return block[:i]
		}
	}
	return ""
}
