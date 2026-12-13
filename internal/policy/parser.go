package policy

import (
	"errors"
	"strings"
)

var ErrShellSyntax = errors.New("unparseable shell syntax")

type WordToken struct {
	Raw           string   `json:"raw"`
	Value         string   `json:"value"`
	Substitutions []string `json:"substitutions,omitempty"`
}

type RedirectSpec struct {
	Op            string    `json:"op"`
	Target        WordToken `json:"target"`
	HeredocBody   string    `json:"heredocBody,omitempty"`
	HeredocQuoted bool      `json:"heredocQuoted,omitempty"`
}

type SimpleCommand struct {
	EnvAssigns map[string]WordToken `json:"envAssigns,omitempty"`
	Words      []WordToken          `json:"words"`
	Redirects  []RedirectSpec       `json:"redirects,omitempty"`
	RawExcerpt string               `json:"rawExcerpt"`
}

type NodeKind string

const (
	NodeSimple   NodeKind = "simple"
	NodePipeline NodeKind = "pipeline"
	NodeSubshell NodeKind = "subshell"
	NodeSequence NodeKind = "sequence"
)

type ASTNode struct {
	Kind      NodeKind
	Simple    *SimpleCommand
	Stages    []*ASTNode       // for NodePipeline
	SubBody   *ASTNode         // for NodeSubshell
	SubRedirs []RedirectSpec   // for NodeSubshell
	SeqItems  []SequenceMember // for NodeSequence
}

type SequenceMember struct {
	Op   string // "", ";", "&&", "||", "&", "\n"
	Node *ASTNode
}

type lexToken struct {
	kind          string // "WORD", "OP", "REDIR"
	val           string
	word          WordToken
	heredocBody   string
	heredocQuoted bool
}

type pendingHeredoc struct {
	tokIdx    int
	delim     string
	stripTabs bool
}

// ParseShell parses a bash command string into a quote- and heredoc-aware compound AST.
func ParseShell(src string) (*ASTNode, error) {
	toks, err := tokenizeShell(src)
	if err != nil {
		return nil, err
	}
	if len(toks) == 0 {
		return &ASTNode{Kind: NodeSequence}, nil
	}
	p := &shellParser{toks: toks}
	node, err := p.parseSequence(false)
	if err != nil {
		return nil, err
	}
	return node, nil
}

func tokenizeShell(src string) ([]lexToken, error) {
	var toks []lexToken
	var heredocs []pendingHeredoc
	i := 0
	n := len(src)

	consumeHeredocs := func(pos int) (int, error) {
		if len(heredocs) == 0 {
			return pos, nil
		}
		cur := pos
		for _, hd := range heredocs {
			var lines []string
			matched := false
			for cur < n {
				nl := strings.IndexByte(src[cur:], '\n')
				var line string
				if nl == -1 {
					line = src[cur:]
					cur = n
				} else {
					line = src[cur : cur+nl]
					cur = cur + nl + 1
				}
				check := strings.TrimRight(line, "\r")
				if hd.stripTabs {
					check = strings.TrimLeft(check, "\t")
				}
				if check == hd.delim {
					matched = true
					break
				}
				lines = append(lines, line)
			}
			if !matched && hd.delim != "" {
				return cur, ErrShellSyntax
			}
			body := strings.Join(lines, "\n")
			toks[hd.tokIdx].heredocBody = body
			if !toks[hd.tokIdx].heredocQuoted {
				// Extract any command substitutions inside unquoted heredoc
				subs, err := extractSubstitutionsFromText(body)
				if err != nil {
					return cur, err
				}
				toks[hd.tokIdx].word.Substitutions = append(toks[hd.tokIdx].word.Substitutions, subs...)
			}
		}
		heredocs = nil
		return cur, nil
	}

	for i < n {
		ch := src[i]
		if ch == ' ' || ch == '\t' || ch == '\r' {
			i++
			continue
		}
		if ch == '\\' && i+1 < n && src[i+1] == '\n' {
			i += 2
			continue
		}
		if ch == '#' {
			nl := strings.IndexByte(src[i:], '\n')
			if nl == -1 {
				break
			}
			i += nl
			continue
		}
		if ch == '\n' {
			toks = append(toks, lexToken{kind: "OP", val: "\n"})
			nextPos, err := consumeHeredocs(i + 1)
			if err != nil {
				return nil, err
			}
			i = nextPos
			continue
		}

		// Process substitution <(...) or >(...)
		if (ch == '<' || ch == '>') && i+1 < n && src[i+1] == '(' {
			inner, nextPos, err := extractBalancedDollarParen("$" + src[i+1:])
			if err != nil {
				return nil, err
			}
			endIdx := i + nextPos
			raw := src[i:endIdx]
			toks = append(toks, lexToken{
				kind: "WORD",
				val:  raw,
				word: WordToken{Raw: raw, Value: "/dev/fd/63", Substitutions: []string{inner}},
			})
			i = endIdx
			continue
		}

		if strings.HasPrefix(src[i:], "&&") || strings.HasPrefix(src[i:], "||") {
			toks = append(toks, lexToken{kind: "OP", val: src[i : i+2]})
			i += 2
			continue
		}
		if strings.HasPrefix(src[i:], "|&") {
			toks = append(toks, lexToken{kind: "OP", val: "|"})
			i += 2
			continue
		}
		if strings.HasPrefix(src[i:], ";;") {
			toks = append(toks, lexToken{kind: "OP", val: ";"})
			i += 2
			continue
		}
		if strings.HasPrefix(src[i:], "&>>") {
			toks = append(toks, lexToken{kind: "REDIR", val: "&>>"})
			i += 3
			continue
		}
		if strings.HasPrefix(src[i:], "&>") {
			toks = append(toks, lexToken{kind: "REDIR", val: "&>"})
			i += 2
			continue
		}
		if ch == ';' || ch == '|' || ch == '&' || ch == '(' || ch == ')' {
			toks = append(toks, lexToken{kind: "OP", val: string(ch)})
			i++
			continue
		}

		// Numeric fd prefix before > or <
		if ch >= '0' && ch <= '9' {
			j := i
			for j < n && src[j] >= '0' && src[j] <= '9' {
				j++
			}
			if j < n && (src[j] == '>' || src[j] == '<') {
				i = j
				ch = src[i]
			}
		}

		if ch == '>' || ch == '<' {
			op := string(ch)
			for _, cand := range []string{"<<<", "<<-", "<<", ">>", ">|", "<>", ">&", "<&", ">", "<"} {
				if strings.HasPrefix(src[i:], cand) {
					op = cand
					i += len(cand)
					break
				}
			}
			rTok := lexToken{kind: "REDIR", val: op}
			toks = append(toks, rTok)
			rIdx := len(toks) - 1

			if op == "<<" || op == "<<-" {
				for i < n && (src[i] == ' ' || src[i] == '\t') {
					i++
				}
				dStart := i
				var dBuf strings.Builder
				quoted := false
				for i < n && !strings.ContainsRune(" \t\r\n;&|()", rune(src[i])) {
					if src[i] == '\'' || src[i] == '"' {
						quoted = true
						q := src[i]
						i++
						for i < n && src[i] != q {
							dBuf.WriteByte(src[i])
							i++
						}
						if i >= n {
							return nil, ErrShellSyntax
						}
						i++
					} else if src[i] == '\\' && i+1 < n {
						quoted = true
						dBuf.WriteByte(src[i+1])
						i += 2
					} else {
						dBuf.WriteByte(src[i])
						i++
					}
				}
				delim := dBuf.String()
				toks[rIdx].heredocQuoted = quoted
				wt := WordToken{Raw: src[dStart:i], Value: delim}
				toks = append(toks, lexToken{kind: "WORD", val: wt.Raw, word: wt})
				heredocs = append(heredocs, pendingHeredoc{tokIdx: rIdx, delim: delim, stripTabs: op == "<<-"})
			}
			continue
		}

		// Parse word token with single/double quotes and $(...) / `...` substitutions
		wStart := i
		var valBuf strings.Builder
		var subs []string
		for i < n {
			c := src[i]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == ';' || c == '|' || c == '&' || c == '(' || c == ')' || c == '<' || c == '>' {
				break
			}
			if c == '\\' {
				if i+1 < n {
					if src[i+1] != '\n' {
						valBuf.WriteByte(src[i+1])
					}
					i += 2
				} else {
					i++
				}
				continue
			}
			if c == '$' && i+1 < n && src[i+1] == '\'' {
				decoded, consumed, err := parseANSICSingleQuote(src[i:])
				if err != nil {
					return nil, err
				}
				valBuf.WriteString(decoded)
				i += consumed
				continue
			}
			if c == '$' && i+1 < n && src[i+1] == '"' {
				i++
				continue
			}
			if c == '\'' {
				endSq := strings.IndexByte(src[i+1:], '\'')
				if endSq == -1 {
					return nil, ErrShellSyntax
				}
				valBuf.WriteString(src[i+1 : i+1+endSq])
				i = i + 1 + endSq + 1
				continue
			}
			if c == '"' {
				i++
				for i < n && src[i] != '"' {
					dc := src[i]
					if dc == '\\' && i+1 < n {
						if src[i+1] == '"' || src[i+1] == '\\' || src[i+1] == '$' || src[i+1] == '`' || src[i+1] == '\n' {
							if src[i+1] != '\n' {
								valBuf.WriteByte(src[i+1])
							}
							i += 2
						} else {
							valBuf.WriteByte(dc)
							i++
						}
						continue
					}
					if dc == '$' && i+1 < n && src[i+1] == '(' {
						inner, consumed, err := extractBalancedDollarParen(src[i:])
						if err != nil {
							return nil, err
						}
						if inner != "" {
							subs = append(subs, inner)
						}
						valBuf.WriteString("$(__SUB__)")
						i += consumed
						continue
					}
					if dc == '`' {
						inner, consumed, err := extractBackticks(src[i:])
						if err != nil {
							return nil, err
						}
						if inner != "" {
							subs = append(subs, inner)
						}
						valBuf.WriteString("$(__SUB__)")
						i += consumed
						continue
					}
					valBuf.WriteByte(dc)
					i++
				}
				if i >= n {
					return nil, ErrShellSyntax
				}
				i++
				continue
			}
			if c == '$' && i+1 < n && src[i+1] == '(' {
				inner, consumed, err := extractBalancedDollarParen(src[i:])
				if err != nil {
					return nil, err
				}
				if inner != "" {
					subs = append(subs, inner)
				}
				valBuf.WriteString("$(__SUB__)")
				i += consumed
				continue
			}
			if c == '`' {
				inner, consumed, err := extractBackticks(src[i:])
				if err != nil {
					return nil, err
				}
				if inner != "" {
					subs = append(subs, inner)
				}
				valBuf.WriteString("$(__SUB__)")
				i += consumed
				continue
			}
			valBuf.WriteByte(c)
			i++
		}
		raw := src[wStart:i]
		toks = append(toks, lexToken{
			kind: "WORD",
			val:  raw,
			word: WordToken{Raw: raw, Value: valBuf.String(), Substitutions: subs},
		})
	}
	if len(heredocs) > 0 {
		if _, err := consumeHeredocs(n); err != nil {
			return nil, err
		}
	}
	return toks, nil
}

func extractSubstitutionsFromText(s string) ([]string, error) {
	var subs []string
	i := 0
	for i < len(s) {
		if s[i] == '\\' && i+1 < len(s) {
			i += 2
			continue
		}
		if s[i] == '$' && i+1 < len(s) && s[i+1] == '(' {
			inner, consumed, err := extractBalancedDollarParen(s[i:])
			if err != nil {
				return nil, err
			}
			if inner != "" {
				subs = append(subs, inner)
			}
			i += consumed
			continue
		}
		if s[i] == '`' {
			inner, consumed, err := extractBackticks(s[i:])
			if err != nil {
				return nil, err
			}
			if inner != "" {
				subs = append(subs, inner)
			}
			i += consumed
			continue
		}
		i++
	}
	return subs, nil
}

func extractBalancedDollarParen(src string) (string, int, error) {
	if strings.HasPrefix(src, "$((") {
		depth := 0
		i := 1
		var innerSubs []string
		for i < len(src) {
			if src[i] == '$' && i+1 < len(src) && src[i+1] == '(' && !strings.HasPrefix(src[i:], "$((") {
				subCmd, consumed, err := extractBalancedDollarParen(src[i:])
				if err != nil {
					return "", 0, err
				}
				if subCmd != "" {
					innerSubs = append(innerSubs, subCmd)
				}
				i += consumed
				continue
			}
			if src[i] == '`' {
				subCmd, consumed, err := extractBackticks(src[i:])
				if err != nil {
					return "", 0, err
				}
				if subCmd != "" {
					innerSubs = append(innerSubs, subCmd)
				}
				i += consumed
				continue
			}
			if src[i] == '(' {
				depth++
			} else if src[i] == ')' {
				depth--
				if depth == 0 {
					return strings.Join(innerSubs, " ; "), i + 1, nil
				}
			}
			i++
		}
		return "", 0, ErrShellSyntax
	}

	depth := 1
	i := 2
	inSq := false
	inDq := false
	for i < len(src) {
		ch := src[i]
		if inSq {
			if ch == '\'' {
				inSq = false
			}
			i++
			continue
		}
		if ch == '\\' {
			i += 2
			continue
		}
		if inDq {
			if ch == '"' {
				inDq = false
			} else if ch == '$' && i+1 < len(src) && src[i+1] == '(' {
				depth++
				i += 2
				continue
			}
			i++
			continue
		}
		if ch == '\'' {
			inSq = true
		} else if ch == '"' {
			inDq = true
		} else if ch == '(' {
			depth++
		} else if ch == ')' {
			depth--
			if depth == 0 {
				return src[2:i], i + 1, nil
			}
		}
		i++
	}
	return "", 0, ErrShellSyntax
}

func extractBackticks(src string) (string, int, error) {
	i := 1
	var buf strings.Builder
	for i < len(src) {
		ch := src[i]
		if ch == '\\' {
			if i+1 < len(src) && (src[i+1] == '`' || src[i+1] == '$' || src[i+1] == '\\') {
				buf.WriteByte(src[i+1])
				i += 2
				continue
			}
			buf.WriteByte(ch)
			i++
			continue
		}
		if ch == '`' {
			return buf.String(), i + 1, nil
		}
		buf.WriteByte(ch)
		i++
	}
	return "", 0, ErrShellSyntax
}

type shellParser struct {
	toks []lexToken
	pos  int
}

func (p *shellParser) peek() *lexToken {
	if p.pos >= len(p.toks) {
		return nil
	}
	return &p.toks[p.pos]
}

func (p *shellParser) next() *lexToken {
	t := p.peek()
	if t != nil {
		p.pos++
	}
	return t
}

func (p *shellParser) skipSeparators(includeSemicolon bool) {
	for {
		t := p.peek()
		if t == nil || t.kind != "OP" {
			return
		}
		if t.val == "\n" || (includeSemicolon && t.val == ";") {
			p.pos++
			continue
		}
		return
	}
}

func (p *shellParser) parseSequence(stopAtCloseParen bool) (*ASTNode, error) {
	p.skipSeparators(true)
	var items []SequenceMember
	pendingOp := ""

	for {
		t := p.peek()
		if t == nil {
			break
		}
		if stopAtCloseParen && t.kind == "OP" && t.val == ")" {
			break
		}
		if t.kind == "OP" && (t.val == ";" || t.val == "\n" || t.val == "&" || t.val == "&&" || t.val == "||") {
			pendingOp = t.val
			p.pos++
			p.skipSeparators(false)
			continue
		}
		pl, err := p.parsePipeline()
		if err != nil {
			return nil, err
		}
		if pl != nil {
			items = append(items, SequenceMember{Op: pendingOp, Node: pl})
			pendingOp = ""
		}
		t = p.peek()
		if t != nil && t.kind == "OP" && (t.val == ";" || t.val == "\n" || t.val == "&" || t.val == "&&" || t.val == "||") {
			pendingOp = t.val
			p.pos++
			p.skipSeparators(false)
		}
	}

	if len(items) == 1 && items[0].Op == "" {
		return items[0].Node, nil
	}
	return &ASTNode{Kind: NodeSequence, SeqItems: items}, nil
}

func (p *shellParser) parsePipeline() (*ASTNode, error) {
	var stages []*ASTNode
	for {
		t := p.peek()
		if t != nil && t.kind == "WORD" && t.word.Value == "!" {
			p.pos++
		}
		st, err := p.parseCommand()
		if err != nil {
			return nil, err
		}
		if st == nil {
			break
		}
		stages = append(stages, st)
		t = p.peek()
		if t != nil && t.kind == "OP" && t.val == "|" {
			p.pos++
			p.skipSeparators(false)
			continue
		}
		break
	}
	if len(stages) == 0 {
		return nil, nil
	}
	if len(stages) == 1 {
		return stages[0], nil
	}
	return &ASTNode{Kind: NodePipeline, Stages: stages}, nil
}

func (p *shellParser) parseCommand() (*ASTNode, error) {
	t := p.peek()
	if t == nil {
		return nil, nil
	}
	if t.kind == "OP" && t.val == "(" {
		p.pos++
		inner, err := p.parseSequence(true)
		if err != nil {
			return nil, err
		}
		end := p.next()
		if end == nil || end.kind != "OP" || end.val != ")" {
			return nil, ErrShellSyntax
		}
		var redirs []RedirectSpec
		for {
			rt := p.peek()
			if rt == nil || rt.kind != "REDIR" {
				break
			}
			rSpec, err := p.consumeRedir()
			if err != nil {
				return nil, err
			}
			redirs = append(redirs, rSpec)
		}
		return &ASTNode{Kind: NodeSubshell, SubBody: inner, SubRedirs: redirs}, nil
	}

	cmd := &SimpleCommand{
		EnvAssigns: map[string]WordToken{},
	}
	var rawParts []string

	for {
		cur := p.peek()
		if cur == nil || cur.kind == "OP" {
			break
		}
		if cur.kind == "REDIR" {
			rSpec, err := p.consumeRedir()
			if err != nil {
				return nil, err
			}
			cmd.Redirects = append(cmd.Redirects, rSpec)
			rawParts = append(rawParts, rSpec.Op, rSpec.Target.Raw)
			continue
		}
		p.pos++
		wt := cur.word
		// Unwrap shell control keywords so `if true; then sudo id; fi` exposes `sudo`
		if len(cmd.Words) == 0 {
			switch wt.Value {
			case "then", "do", "else", "elif", "{", "}", "fi", "done":
				if len(cmd.Redirects) == 0 && len(cmd.EnvAssigns) == 0 {
					continue
				}
			}
			if eq := strings.IndexByte(wt.Value, '='); eq > 0 && isValidEnvIdent(wt.Value[:eq]) {
				cmd.EnvAssigns[wt.Value[:eq]] = WordToken{
					Raw:           wt.Raw,
					Value:         wt.Value[eq+1:],
					Substitutions: wt.Substitutions,
				}
				rawParts = append(rawParts, wt.Raw)
				continue
			}
		}
		cmd.Words = append(cmd.Words, wt)
		rawParts = append(rawParts, wt.Raw)
	}

	if len(cmd.Words) == 0 && len(cmd.Redirects) == 0 && len(cmd.EnvAssigns) == 0 {
		return nil, nil
	}
	cmd.RawExcerpt = strings.Join(rawParts, " ")
	return &ASTNode{Kind: NodeSimple, Simple: cmd}, nil
}

func (p *shellParser) consumeRedir() (RedirectSpec, error) {
	rt := p.next()
	target := p.next()
	if target == nil || target.kind != "WORD" {
		return RedirectSpec{}, ErrShellSyntax
	}
	return RedirectSpec{
		Op:            rt.val,
		Target:        target.word,
		HeredocBody:   rt.heredocBody,
		HeredocQuoted: rt.heredocQuoted,
	}, nil
}

func isValidEnvIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || (i > 0 && c >= '0' && c <= '9')) {
			return false
		}
	}
	return true
}

func parseANSICSingleQuote(src string) (string, int, error) {
	var out strings.Builder
	i := 2
	for i < len(src) {
		if src[i] == '\'' {
			return out.String(), i + 1, nil
		}
		if src[i] != '\\' {
			out.WriteByte(src[i])
			i++
			continue
		}
		if i+1 >= len(src) {
			return "", 0, ErrShellSyntax
		}
		esc := src[i+1]
		i += 2
		switch esc {
		case 'n':
			out.WriteByte('\n')
		case 'r':
			out.WriteByte('\r')
		case 't':
			out.WriteByte('\t')
		case '\\', '\'', '"':
			out.WriteByte(esc)
		case 'x':
			val := byte(0)
			digits := 0
			for digits < 2 && i < len(src) {
				d, ok := hexVal(src[i])
				if !ok {
					break
				}
				val = val*16 + d
				i++
				digits++
			}
			if digits > 0 {
				out.WriteByte(val)
			}
		default:
			if esc >= '0' && esc <= '7' {
				val := esc - '0'
				for digits := 1; digits < 3 && i < len(src) && src[i] >= '0' && src[i] <= '7'; digits++ {
					val = val*8 + (src[i] - '0')
					i++
				}
				out.WriteByte(val)
			} else {
				out.WriteByte(esc)
			}
		}
	}
	return "", 0, ErrShellSyntax
}

func hexVal(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	default:
		return 0, false
	}
}
