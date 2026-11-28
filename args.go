package mcptool

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"strings"
)

// schema is what registration reads from a tool's input schema (design §2.2).
type schema struct {
	props    map[string][]string // name -> the property's JSON types ("" when it declares none)
	required []string            // sorted
}

// parseSchema checks rules 1 and 2 of design §2.2.
func parseSchema(raw json.RawMessage) (*schema, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("mcptool: the input schema is not a JSON object")
	}
	var s struct {
		Type                 json.RawMessage            `json:"type"`
		AdditionalProperties json.RawMessage            `json:"additionalProperties"`
		Properties           map[string]json.RawMessage `json:"properties"`
		Required             json.RawMessage            `json:"required"`
	}
	if err := json.Unmarshal(trimmed, &s); err != nil {
		return nil, fmt.Errorf("mcptool: the input schema: %v", err)
	}
	if string(bytes.TrimSpace(s.Type)) != `"object"` {
		return nil, errors.New(`mcptool: the input schema's type is not "object"`)
	}
	if string(bytes.TrimSpace(s.AdditionalProperties)) != "false" {
		return nil, errors.New("mcptool: the input schema is not closed (additionalProperties must be false)")
	}
	out := &schema{props: map[string][]string{}}
	for name, p := range s.Properties {
		var prop struct {
			Type json.RawMessage `json:"type"`
		}
		if err := json.Unmarshal(p, &prop); err != nil {
			return nil, fmt.Errorf("mcptool: property %q is not an object", clip(name))
		}
		out.props[name] = schemaTypes(prop.Type)
	}
	if len(bytes.TrimSpace(s.Required)) > 0 && string(bytes.TrimSpace(s.Required)) != "null" {
		if err := json.Unmarshal(s.Required, &out.required); err != nil {
			return nil, errors.New("mcptool: required is not an array of strings")
		}
		for _, r := range out.required {
			if _, ok := out.props[r]; !ok {
				return nil, fmt.Errorf("mcptool: required %q is not a property", clip(r))
			}
		}
		sort.Strings(out.required)
	}
	return out, nil
}

func schemaTypes(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		return []string{one}
	}
	var many []string
	if json.Unmarshal(raw, &many) == nil {
		return many
	}
	return nil
}

// field is one argument's place in the Go type.
type field struct {
	index []int
	typ   reflect.Type
}

var (
	jsonUnmarshaler = reflect.TypeOf((*json.Unmarshaler)(nil)).Elem()
	textUnmarshaler = reflect.TypeOf((*encoding.TextUnmarshaler)(nil)).Elem()
)

// opaque reports whether a type decodes itself: matching names stops there
// (design §2.3).
func opaque(t reflect.Type) bool {
	return t.Kind() == reflect.Interface || t.Implements(jsonUnmarshaler) || t.Implements(textUnmarshaler) ||
		reflect.PointerTo(t).Implements(jsonUnmarshaler) || reflect.PointerTo(t).Implements(textUnmarshaler)
}

// structFields applies the field rules of design §2.2 to a struct type and
// returns its arguments by json name.
func structFields(t reflect.Type) (map[string]field, error) {
	out := map[string]field{}
	if err := collectFields(t, nil, out); err != nil {
		return nil, err
	}
	return out, nil
}

func collectFields(t reflect.Type, index []int, out map[string]field) error {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		idx := append(append([]int(nil), index...), i)
		if f.Anonymous && tag == "" {
			ft := f.Type
			if ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			if ft.Kind() == reflect.Struct && !opaque(ft) {
				if err := collectFields(ft, idx, out); err != nil {
					return err
				}
				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(tag, ",")
		if name == "" {
			return fmt.Errorf("mcptool: field %s of %s states no json name", f.Name, t)
		}
		if _, dup := out[name]; dup {
			return fmt.Errorf("mcptool: two fields of %s are named %q", t, name)
		}
		out[name] = field{index: idx, typ: f.Type}
	}
	return nil
}

// checkNested applies the field rules to every struct type an argument can
// hold (design §2.2, rule 3), remembering the types seen so that a type that
// contains itself ends the walk.
func checkNested(t reflect.Type, seen map[reflect.Type]map[string]field) error {
	for {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			if opaque(t) {
				return nil
			}
			t = t.Elem()
			continue
		}
		break
	}
	if t.Kind() != reflect.Struct || opaque(t) {
		return nil
	}
	if _, done := seen[t]; done {
		return nil
	}
	fields, err := structFields(t)
	if err != nil {
		return err
	}
	seen[t] = fields
	for _, f := range fields {
		if err := checkNested(f.typ, seen); err != nil {
			return err
		}
	}
	return nil
}

// decoder reads one tool's arguments into A (design §2.3).
type decoder struct {
	schema *schema
	typ    reflect.Type
	fields map[string]field
	// nested holds the field table of every struct type the arguments can
	// hold, computed once at registration.
	nested map[reflect.Type]map[string]field
}

func newDecoder(sch *schema, typ reflect.Type) (*decoder, error) {
	if typ.Kind() != reflect.Struct {
		return nil, fmt.Errorf("mcptool: the arguments type %s is not a struct", typ)
	}
	fields, err := structFields(typ)
	if err != nil {
		return nil, err
	}
	for name := range fields {
		if _, ok := sch.props[name]; !ok {
			return nil, fmt.Errorf("mcptool: field %q of %s is not in the schema's properties", name, typ)
		}
	}
	for name := range sch.props {
		if _, ok := fields[name]; !ok {
			return nil, fmt.Errorf("mcptool: property %q has no field in %s (it would be accepted and ignored)", clip(name), typ)
		}
	}
	seen := map[reflect.Type]map[string]field{typ: fields}
	for _, f := range fields {
		if err := checkNested(f.typ, seen); err != nil {
			return nil, err
		}
	}
	return &decoder{schema: sch, typ: typ, fields: fields, nested: seen}, nil
}

// readObject is step 1: the arguments as names and raw values.
func readObject(args json.RawMessage) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(args, &m); err != nil {
		return nil, NewError(CodeInvalidArguments, "the arguments are not a JSON object")
	}
	return m, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func unknownArgument(name string) *Error {
	n := clip(name)
	return Errorf(CodeInvalidArguments, "unknown argument %q", n).With("argument", n)
}

func isNull(raw json.RawMessage) bool { return string(bytes.TrimSpace(raw)) == "null" }

// decode runs steps 1 to 4 and returns a pointer to the decoded A.
func (d *decoder) decode(args json.RawMessage) (reflect.Value, error) {
	m, err := readObject(args)
	if err != nil {
		return reflect.Value{}, err
	}
	names := sortedKeys(m)
	for _, name := range names { // 2: unknown names, byte for byte
		if _, ok := d.schema.props[name]; !ok {
			return reflect.Value{}, unknownArgument(name)
		}
	}
	for _, name := range d.schema.required { // 3: missing required (absent or null)
		if raw, ok := m[name]; !ok || isNull(raw) {
			n := clip(name)
			return reflect.Value{}, Errorf(CodeMissingArgument, "missing required argument %q", n).With("argument", n)
		}
	}
	v := reflect.New(d.typ)
	for _, name := range names { // 4: types
		raw := m[name]
		if isNull(raw) {
			continue
		}
		f := d.fields[name]
		if path, ok := d.unknownIn(raw, f.typ); ok {
			n := clip(name)
			return reflect.Value{}, Errorf(CodeInvalidArguments, "argument %q: unknown field %q", n, clip(path)).With("argument", n)
		}
		dst := fieldValue(v.Elem(), f.index)
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(dst.Addr().Interface()); err != nil {
			return reflect.Value{}, typeError(name, d.schema.props[name], err)
		}
	}
	return v, nil
}

// fieldValue walks index from v, allocating nil embedded pointers.
func fieldValue(v reflect.Value, index []int) reflect.Value {
	for i, x := range index {
		if i > 0 && v.Kind() == reflect.Pointer {
			if v.IsNil() {
				v.Set(reflect.New(v.Type().Elem()))
			}
			v = v.Elem()
		}
		v = v.Field(x)
	}
	return v
}

// unknownIn parses raw once and walks it against t (design §2.3): the path
// of the first object key that names no field of the struct it lands on,
// matched byte for byte, keys in lexical order. One parse and one walk keep
// the cost linear in the size of the value, however deep it nests.
func (d *decoder) unknownIn(raw json.RawMessage, t reflect.Type) (string, bool) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return "", false // not valid JSON: the decoder reports it
	}
	return d.walk(v, t, "")
}

func (d *decoder) walk(v any, t reflect.Type, path string) (string, bool) {
	for t.Kind() == reflect.Pointer && !opaque(t) {
		t = t.Elem()
	}
	if opaque(t) {
		return "", false
	}
	switch t.Kind() {
	case reflect.Struct:
		obj, ok := v.(map[string]any)
		if !ok {
			return "", false // not an object: the decoder reports the type
		}
		fields := d.nested[t]
		for _, k := range sortedKeys(obj) {
			f, ok := fields[k]
			p := joinPath(path, k)
			if !ok {
				return p, true
			}
			if q, bad := d.walk(obj[k], f.typ, p); bad {
				return q, true
			}
		}
	case reflect.Slice, reflect.Array:
		arr, ok := v.([]any)
		if !ok {
			return "", false
		}
		for i, e := range arr {
			if q, bad := d.walk(e, t.Elem(), joinPath(path, strconv.Itoa(i))); bad {
				return q, true
			}
		}
	case reflect.Map:
		obj, ok := v.(map[string]any)
		if !ok {
			return "", false
		}
		for _, k := range sortedKeys(obj) {
			if q, bad := d.walk(obj[k], t.Elem(), joinPath(path, k)); bad {
				return q, true
			}
		}
	}
	return "", false
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// typeError words a decoding error without Go type names (design §2.3).
func typeError(name string, types []string, err error) *Error {
	n := clip(name)
	var te *json.UnmarshalTypeError
	if errors.As(err, &te) {
		if te.Field == "" {
			return Errorf(CodeInvalidArguments, "argument %q must be %s", n, schemaWords(types)).With("argument", n)
		}
		return Errorf(CodeInvalidArguments, "argument %q: %s must be %s", n, clip(te.Field), kindWords(te.Type)).With("argument", n)
	}
	return Errorf(CodeInvalidArguments, "argument %q is not valid JSON for its type", n).With("argument", n)
}

var typeWords = map[string]string{
	"string": "a string", "integer": "an integer", "number": "a number",
	"boolean": "a boolean", "array": "an array", "object": "an object", "null": "null",
}

func schemaWords(types []string) string {
	var words []string
	for _, t := range types {
		if w, ok := typeWords[t]; ok {
			words = append(words, w)
		}
	}
	switch len(words) {
	case 0:
		return "a valid value"
	case 1:
		return words[0]
	}
	return "one of " + strings.Join(words, ", ")
}

func kindWords(t reflect.Type) string {
	if t == nil {
		return "a valid value"
	}
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	switch t.Kind() {
	case reflect.String:
		return "a string"
	case reflect.Bool:
		return "a boolean"
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		return "an integer"
	case reflect.Float32, reflect.Float64:
		return "a number"
	case reflect.Slice:
		if t.Elem().Kind() == reflect.Uint8 {
			return "a string" // []byte travels as base64
		}
		return "an array"
	case reflect.Array:
		return "an array"
	case reflect.Map, reflect.Struct:
		return "an object"
	}
	return "a valid value"
}
