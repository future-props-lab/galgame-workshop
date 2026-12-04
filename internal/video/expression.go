package video

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

type token struct{ kind, value string }

var numberToken = regexp.MustCompile(`^-?[0-9]+(?:\.[0-9]+)?`)
var identifierToken = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]*`)

func expressionTokens(source string) ([]token, error) {
	out := []token{}
	for position := 0; position < len(source); {
		start := position
		for position < len(source) {
			r, n := utf8.DecodeRuneInString(source[position:])
			if !unicode.IsSpace(r) && !(r >= 0x1c && r <= 0x1f) {
				break
			}
			position += n
		}
		if position == len(source) {
			r, _ := utf8.DecodeRuneInString(source[start:])
			return nil, fmt.Errorf("条件表达式包含不支持的字符：%c", r)
		}
		remaining := source[position:]
		value := ""
		kind := ""
		if remaining[0] == '\'' || remaining[0] == '"' {
			quote := remaining[0]
			for i := 1; i < len(remaining); i++ {
				if remaining[i] == '\\' {
					i++
					continue
				}
				if remaining[i] == quote {
					value = remaining[:i+1]
					kind = "string"
					break
				}
			}
		} else if value = numberToken.FindString(remaining); value != "" {
			kind = "number"
		} else {
			for _, operator := range []string{"===", "!==", "==", "!=", ">=", "<=", "&&", "||", ">", "<", "!"} {
				if strings.HasPrefix(remaining, operator) {
					value, kind = operator, "operator"
					break
				}
			}
			if value == "" && (remaining[0] == '(' || remaining[0] == ')') {
				value, kind = remaining[:1], "paren"
			}
			if value == "" {
				value = identifierToken.FindString(remaining)
				if value != "" {
					kind = "identifier"
				}
			}
		}
		if value == "" {
			r, _ := utf8.DecodeRuneInString(source[start:])
			return nil, fmt.Errorf("条件表达式包含不支持的字符：%c", r)
		}
		out = append(out, token{kind, value})
		position += len(value)
	}
	return out, nil
}

type expressionParser struct {
	tokens        []token
	cursor, depth int
	values        map[string]any
}

func (p *expressionParser) at(value string) bool {
	return p.cursor < len(p.tokens) && p.tokens[p.cursor].value == value
}
func (p *expressionParser) primary() (any, error) {
	if p.cursor >= len(p.tokens) {
		return nil, fmt.Errorf("条件表达式不完整")
	}
	t := p.tokens[p.cursor]
	p.cursor++
	if t.kind == "paren" && t.value == "(" {
		p.depth++
		if p.depth > 128 {
			return nil, fmt.Errorf("条件表达式嵌套过深")
		}
		value, err := p.or()
		p.depth--
		if err != nil {
			return nil, err
		}
		if !p.at(")") {
			return nil, fmt.Errorf("条件表达式缺少右括号")
		}
		p.cursor++
		return value, nil
	}
	if t.kind == "number" {
		return json.Number(t.value), nil
	}
	if t.kind == "string" {
		if t.value[0] == '\'' {
			return strings.ReplaceAll(t.value[1:len(t.value)-1], `\'`, "'"), nil
		}
		var value string
		if err := json.Unmarshal([]byte(t.value), &value); err != nil {
			return nil, fmt.Errorf("条件字符串格式无效")
		}
		return value, nil
	}
	if t.kind != "identifier" {
		return nil, fmt.Errorf("条件表达式需要变量或常量")
	}
	if t.value == "true" {
		return true, nil
	}
	if t.value == "false" {
		return false, nil
	}
	value, exists := p.values[t.value]
	if !exists {
		return nil, fmt.Errorf("未声明的变量：%s", t.value)
	}
	return value, nil
}
func (p *expressionParser) unary() (any, error) {
	if p.at("!") {
		p.cursor++
		p.depth++
		if p.depth > 128 {
			return nil, fmt.Errorf("条件表达式嵌套过深")
		}
		value, err := p.unary()
		p.depth--
		return !truth(value), err
	}
	return p.primary()
}
func (p *expressionParser) comparison() (any, error) {
	left, err := p.unary()
	if err != nil {
		return nil, err
	}
	if p.cursor >= len(p.tokens) {
		return left, nil
	}
	operator := p.tokens[p.cursor].value
	if operator != "===" && operator != "!==" && operator != "==" && operator != "!=" && operator != ">" && operator != "<" && operator != ">=" && operator != "<=" {
		return left, nil
	}
	p.cursor++
	right, err := p.unary()
	if err != nil {
		return nil, err
	}
	ln, lf, lv := numeric(left)
	rn, rf, rv := numeric(right)
	if operator == "===" || operator == "!==" || operator == "==" || operator == "!=" {
		equal := reflect.TypeOf(left) == reflect.TypeOf(right) && reflect.DeepEqual(left, right)
		if lv && rv {
			equal = lf == rf && ln.Cmp(rn) == 0
		}
		if operator == "!=" || operator == "!==" {
			equal = !equal
		}
		return equal, nil
	}
	if !lv || !rv {
		return nil, fmt.Errorf("大小比较只支持数值变量")
	}
	cmp := ln.Cmp(rn)
	switch operator {
	case ">":
		return cmp > 0, nil
	case "<":
		return cmp < 0, nil
	case ">=":
		return cmp >= 0, nil
	default:
		return cmp <= 0, nil
	}
}
func (p *expressionParser) and() (any, error) {
	value, err := p.comparison()
	if err != nil {
		return nil, err
	}
	for p.at("&&") {
		p.cursor++
		right, e := p.comparison()
		if e != nil {
			return nil, e
		}
		value = truth(value) && truth(right)
	}
	return value, nil
}
func (p *expressionParser) or() (any, error) {
	value, err := p.and()
	if err != nil {
		return nil, err
	}
	for p.at("||") {
		p.cursor++
		right, e := p.and()
		if e != nil {
			return nil, e
		}
		value = truth(value) || truth(right)
	}
	return value, nil
}
func evaluate(source string, values map[string]any) (bool, error) {
	tokens, err := expressionTokens(source)
	if err != nil {
		return false, err
	}
	parser := expressionParser{tokens: tokens, values: values}
	value, err := parser.or()
	if err != nil {
		return false, err
	}
	if parser.cursor != len(tokens) {
		return false, fmt.Errorf("条件表达式存在多余内容")
	}
	return truth(value), nil
}
