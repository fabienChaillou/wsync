package tfvars

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/zclconf/go-cty/cty"
)

var (
	numberRe = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?`)
	wordRe   = regexp.MustCompile(`^[A-Za-z]+`)
)

var keywords = map[string]cty.Value{
	"True": cty.True, "False": cty.False, "None": cty.NullVal(cty.DynamicPseudoType),
	"true": cty.True, "false": cty.False, "null": cty.NullVal(cty.DynamicPseudoType),
}

// ParseValue convertit une valeur de la base en valeur Terraform.
//
// Un littéral Python (ou JSON) complet est converti dans le type correspondant.
// Tout le reste est une chaîne, conservée telle quelle : eu-west-1, mais aussi
// un secret comme {x[9}]$ qui ressemble à un dict sans en être un.
func ParseValue(raw string) cty.Value {
	s := strings.TrimSpace(raw)
	if s == "" || !strings.ContainsRune(`[({'"`, rune(s[0])) {
		return parsePlain(raw, s)
	}
	if v, err := parseLiteral(s); err == nil {
		return v
	}
	return cty.StringVal(raw)
}

func parseLiteral(s string) (cty.Value, error) {
	p := &parser{in: s}
	v, err := p.value()
	if err != nil {
		return cty.NilVal, err
	}
	if p.skipSpaces(); p.pos < len(p.in) {
		return cty.NilVal, errors.New("texte inattendu après la valeur")
	}
	return v, nil
}

func parsePlain(raw, s string) cty.Value {
	if v, ok := keywords[s]; ok {
		return v
	}
	// On ne garde un nombre que si son écriture survit à la conversion : la
	// version 1.10 reste "1.10" au lieu de devenir 1.1. Terraform reconvertit
	// lui-même la chaîne si la variable est de type number.
	if numberRe.FindString(s) == s && s != "" {
		if v, err := cty.ParseNumberVal(s); err == nil && v.AsBigFloat().Text('f', -1) == s {
			return v
		}
	}
	return cty.StringVal(raw)
}

type parser struct {
	in  string
	pos int
}

func (p *parser) skipSpaces() {
	for p.pos < len(p.in) && strings.IndexByte(" \t\r\n", p.in[p.pos]) >= 0 {
		p.pos++
	}
}

// accept consomme c s'il est le prochain caractère non blanc.
func (p *parser) accept(c byte) bool {
	p.skipSpaces()
	if p.pos < len(p.in) && p.in[p.pos] == c {
		p.pos++
		return true
	}
	return false
}

func (p *parser) value() (cty.Value, error) {
	switch {
	case p.accept('['):
		return p.list(']')
	case p.accept('('):
		return p.list(')')
	case p.accept('{'):
		return p.dict()
	case p.accept('\''):
		return p.str('\'')
	case p.accept('"'):
		return p.str('"')
	}

	rest := p.in[p.pos:]
	if n := numberRe.FindString(rest); n != "" {
		p.pos += len(n)
		return cty.ParseNumberVal(n)
	}
	word := wordRe.FindString(rest)
	if v, ok := keywords[word]; ok {
		p.pos += len(word)
		return v, nil
	}
	return cty.NilVal, errors.New("valeur attendue")
}

func (p *parser) list(end byte) (cty.Value, error) {
	var items []cty.Value
	for !p.accept(end) {
		item, err := p.value()
		if err != nil {
			return cty.NilVal, err
		}
		items = append(items, item)
		if !p.accept(',') {
			if !p.accept(end) {
				return cty.NilVal, fmt.Errorf("',' ou '%c' attendu", end)
			}
			break
		}
	}
	return cty.TupleVal(items), nil
}

func (p *parser) dict() (cty.Value, error) {
	attrs := map[string]cty.Value{}
	for !p.accept('}') {
		key, err := p.key()
		if err != nil {
			return cty.NilVal, err
		}
		if !p.accept(':') {
			return cty.NilVal, errors.New("':' attendu")
		}
		if attrs[key], err = p.value(); err != nil {
			return cty.NilVal, err
		}
		if !p.accept(',') {
			if !p.accept('}') {
				return cty.NilVal, errors.New("',' ou '}' attendu")
			}
			break
		}
	}
	return cty.ObjectVal(attrs), nil
}

// key lit une clé de dictionnaire : en Terraform, c'est toujours une chaîne.
func (p *parser) key() (string, error) {
	v, err := p.value()
	if err != nil {
		return "", err
	}
	switch {
	case v.IsNull():
	case v.Type() == cty.String:
		return v.AsString(), nil
	case v.Type() == cty.Number:
		return v.AsBigFloat().Text('f', -1), nil
	}
	return "", errors.New("une clé doit être une chaîne ou un nombre")
}

// str lit la suite d'une chaîne dont le guillemet ouvrant est déjà consommé.
func (p *parser) str(quote byte) (cty.Value, error) {
	var b strings.Builder
	for p.pos < len(p.in) {
		c := p.in[p.pos]
		p.pos++
		switch c {
		case quote:
			return cty.StringVal(b.String()), nil
		case '\\':
			r, err := p.escape()
			if err != nil {
				return cty.NilVal, err
			}
			b.WriteRune(r)
		default:
			b.WriteByte(c)
		}
	}
	return cty.NilVal, errors.New("chaîne non terminée")
}

func (p *parser) escape() (rune, error) {
	if p.pos == len(p.in) {
		return 0, errors.New("chaîne non terminée")
	}
	c := p.in[p.pos]
	p.pos++
	switch c {
	case '\\', '\'', '"', '/':
		return rune(c), nil
	case 'n':
		return '\n', nil
	case 'r':
		return '\r', nil
	case 't':
		return '\t', nil
	case 'b':
		return '\b', nil
	case 'f':
		return '\f', nil
	case 'x':
		return p.hex(2)
	case 'U':
		return p.hex(8)
	case 'u':
		r, err := p.hex(4)
		// json.dumps écrit les emojis sous forme de deux \uXXXX.
		if err == nil && utf16.IsSurrogate(r) && strings.HasPrefix(p.in[p.pos:], `\u`) {
			p.pos += 2
			low, err := p.hex(4)
			return utf16.DecodeRune(r, low), err
		}
		return r, err
	}
	return 0, fmt.Errorf(`échappement \%c non géré`, c)
}

func (p *parser) hex(n int) (rune, error) {
	if p.pos+n > len(p.in) {
		return 0, errors.New("échappement incomplet")
	}
	code, err := strconv.ParseUint(p.in[p.pos:p.pos+n], 16, 32)
	if err != nil || code > utf8.MaxRune {
		return 0, errors.New("échappement invalide")
	}
	p.pos += n
	return rune(code), nil
}
