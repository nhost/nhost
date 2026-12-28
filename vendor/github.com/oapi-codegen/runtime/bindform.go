package runtime

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"iter"
	"mime/multipart"
	"net/url"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/oapi-codegen/runtime/types"
)

const jsonTagName = "json"
const formTagName = "form"
const jsonContentType = "application/json"

// formFieldTag returns the struct tag value that names a field on the wire
// for form encoding. The `form` tag is preferred when present and non-empty;
// the `json` tag is the historical fallback, kept for compatibility with
// generated and hand-written structs that carry only json tags. The full tag
// value is returned, so `-` skips and the `,omitempty` option follow
// whichever tag was selected.
func formFieldTag(f reflect.StructField) string {
	if tag, ok := f.Tag.Lookup(formTagName); ok && tag != "" {
		return tag
	}
	return f.Tag.Get(jsonTagName)
}

// MarshalFormIgnoresTextMarshaler restores how MarshalForm wrote a type which
// implements encoding.TextMarshaler before it learned that such a type is a
// single value.
//
// By default a slice or a struct which marshals itself as text is written as
// that text: a net.IP is ip=192.0.2.1. When this is set, MarshalForm does not
// ask a type for its text and writes it as what it is made of instead, so a
// net.IP is the array of bytes ip[0]=192&ip[1]=0&ip[2]=2&ip[3]=1, and a
// struct is its exported fields, or nothing if it has none. Set it when the
// server which reads the form runs a version of this package which only
// understands that layout.
//
// Times, dates and UUIDs are single values either way, and so is any type
// under a property whose encoding declares a style. BindForm needs no
// setting: it reads both layouts.
//
// Like DefaultQueryEncoder, set it once during program initialization; it is
// not safe to mutate concurrently with in-flight requests.
var MarshalFormIgnoresTextMarshaler bool

// BindFormAllowsArrayGaps restores how BindForm read an array whose indexes
// skip some, as in topic[0]=a&topic[2]=c, before it learned to refuse one.
//
// By default the indexes of an array have to run from zero without a gap, and
// a form which skips one is an error. When this is set, the array is as long
// as its highest index says, and the elements the form does not name are left
// at their zero value: the form above binds as ["a", "", "c"].
//
// Setting it lets a request decide how much memory the server allocates. A
// single short key such as topic[4000000]=a makes BindForm allocate four
// million elements, and a larger index allocates more, until the process runs
// out of memory. Anyone who can send a form body can do that, so set this
// only where every client is trusted, or where something in front of BindForm
// has already refused such a form.
//
// Only an index as strconv.Itoa writes it names an element either way.
//
// Like DefaultQueryEncoder, set it once during program initialization; it is
// not safe to mutate concurrently with in-flight requests.
var BindFormAllowsArrayGaps bool

type RequestBodyEncoding struct {
	ContentType string
	Style       string
	Explode     *bool
	Required    *bool
}

func BindMultipart(ptr interface{}, reader multipart.Reader) error {
	const defaultMemory = 32 << 20
	form, err := reader.ReadForm(defaultMemory)
	if err != nil {
		return err
	}
	return BindForm(ptr, form.Value, form.File, nil)
}

// BindForm populates a struct from decoded form values and multipart files.
// Encodings can describe styled arrays and JSON-valued fields. Fields without a
// value at their plain key also accept indexed or bracketed form keys.
//
// It reads what MarshalForm writes. A time, a date, or a type which parses
// itself as a Binder or an encoding.TextUnmarshaler is a single value, read
// from its plain key. Keys which are not well formed are ignored.
//
// An array which is sent with indexed keys has to name every index from zero
// up: a gap is an error, rather than a run of empty elements.
func BindForm(ptr interface{}, form map[string][]string, files map[string][]*multipart.FileHeader, encodings map[string]RequestBodyEncoding) error {
	ptrVal := reflect.Indirect(reflect.ValueOf(ptr))
	if ptrVal.Kind() != reflect.Struct {
		return errors.New("form data body should be a struct")
	}
	tValue := ptrVal.Type()
	data := &formData{values: form, files: files}

	for i := 0; i < tValue.NumField(); i++ {
		field := ptrVal.Field(i)
		tag := formFieldTag(tValue.Field(i))
		if !field.CanInterface() || tag == "-" {
			continue
		}
		tag = strings.Split(tag, ",")[0] // extract the name of the tag
		if enc, ok := encodings[tag]; ok {
			if err := bindEncodedFormField(field, data, tag, enc); err != nil {
				return err
			}
		} else if _, err := bindFormImpl(field, data, tag); err != nil {
			return err
		}
	}

	return nil
}

func bindEncodedFormField(field reflect.Value, data *formData, name string, enc RequestBodyEncoding) error {
	values := data.values[name]
	if enc.ContentType == "" && enc.Required != nil && *enc.Required && len(values) > 0 && values[0] == "" {
		return fmt.Errorf("parameter '%s' is empty, can't bind its value", name)
	}
	// Older clients use indexed and bracketed keys even for a property with an encoding.
	if len(values) == 0 {
		_, err := bindFormImpl(field, data, name)
		return err
	}
	if enc.ContentType != "" {
		if !strings.HasPrefix(enc.ContentType, jsonContentType) {
			return errors.New("unsupported encoding, only application/json is supported")
		}
		return JSONUnmarshal([]byte(values[0]), field.Addr().Interface())
	}

	style, explode := enc.Style, false
	if enc.Style != "" || enc.Explode != nil {
		style, explode = formStyleAndExplode(enc)
	}

	// What a property is decides how its value is read. An array or an object
	// has a serialization for each style, and anything else is a single value
	// whatever the style. An optional pointer or a nullable wrapper around the
	// property doesn't change which of those it is.
	valueType, nullable := field.Type(), false
	for {
		switch {
		case valueType.Kind() == reflect.Pointer:
			valueType = valueType.Elem()
			continue
		case valueType.Kind() == reflect.Map && valueType.Key().Kind() == reflect.Bool:
			valueType, nullable = valueType.Elem(), true
			continue
		}
		break
	}
	// A type which parses itself from text is a single value, whatever it is
	// made of.
	isText := reflect.PointerTo(valueType).Implements(reflect.TypeFor[encoding.TextUnmarshaler]())
	isArray := valueType.Kind() == reflect.Slice && !isText
	isObject := (valueType.Kind() == reflect.Struct || valueType.Kind() == reflect.Map) && !isText

	separator := formStyleSeparator(style)
	switch {
	case style == "deepObject" && (isArray || isObject), style == "" && isArray:
		// deepObject is the bracketed default, and an entry which sets
		// neither style nor explode leaves the default in place, as each
		// does in MarshalForm.
		_, err := bindFormImpl(field, data, name)
		return err
	case separator != "" && isArray:
		if !explode {
			// A delimited array is a single value. A client which repeats the
			// key anyway is still read in full, as it is without an encoding,
			// and an empty value holds no elements.
			var parts []string
			for _, value := range values {
				if value != "" {
					parts = append(parts, strings.Split(value, separator)...)
				}
			}
			values = parts
		}
		_, err := bindFormImpl(field, &formData{values: url.Values{name: values}}, name)
		return err
	case nullable && !isArray && !isObject:
		// BindStringToObject reads the value and wraps it. The styled binder
		// below would take the wrapper, which is a map, for an object.
		return BindStringToObject(values[0], field.Addr().Interface())
	}

	return BindStyledParameterWithOptions(style, name, values[0], field.Addr().Interface(), BindStyledParameterOptions{
		ParamLocation:    ParamLocationUndefined,
		Explode:          explode,
		ValueIsUnescaped: true,
	})
}

// MarshalForm serializes a struct into application/x-www-form-urlencoded
// values.
//
// Properties are written in bracketed form by default: an array becomes
// name[0]=a&name[1]=b, and a nested object or map becomes name[key]=value. A
// time, a date, or a type which marshals itself as text is a single value,
// whatever it is made of (see MarshalFormIgnoresTextMarshaler for the layout
// such a type had before). A nullable property is written as the value it
// holds, and not at all when it is null, which a form can't express. A
// property with an entry in encodings follows that entry instead, mirroring
// the OpenAPI Encoding Object:
//
//   - ContentType: the value is serialized as a single field in that media
//     type. Only application/json is supported.
//   - Style and Explode: arrays and flat objects are serialized as a query
//     parameter of that style would be. "form" (the default when only Explode
//     is set), "spaceDelimited" and "pipeDelimited" write repeated keys
//     (name=a&name=b) when exploded and one delimited value (name=a,b)
//     otherwise; "deepObject" is the bracketed default. Explode defaults to
//     true for "form" and false for the other styles, as in the specification.
//
// An entry which sets none of those leaves the default in place.
func MarshalForm(ptr interface{}, encodings map[string]RequestBodyEncoding) (url.Values, error) {
	ptrVal := reflect.Indirect(reflect.ValueOf(ptr))
	if ptrVal.Kind() != reflect.Struct {
		return nil, errors.New("form data body should be a struct")
	}
	tValue := ptrVal.Type()
	result := make(url.Values)
	for i := 0; i < tValue.NumField(); i++ {
		field := ptrVal.Field(i)
		tag := formFieldTag(tValue.Field(i))
		if !field.CanInterface() || tag == "-" {
			continue
		}
		omitEmpty := strings.HasSuffix(tag, ",omitempty")
		if omitEmpty && field.IsZero() {
			continue
		}
		tag = strings.Split(tag, ",")[0] // extract the name of the tag
		encoding, hasEncoding := encodings[tag]
		switch {
		case hasEncoding && encoding.ContentType != "":
			if !strings.HasPrefix(encoding.ContentType, jsonContentType) {
				return nil, errors.New("unsupported encoding, only application/json is supported")
			}
			if (field.Kind() == reflect.Pointer || field.Kind() == reflect.Interface) && field.IsNil() {
				continue
			}
			data, err := JSONMarshal(field.Interface())
			if err != nil {
				return nil, err
			}
			result[tag] = append(result[tag], string(data))
		case hasEncoding && (encoding.Style != "" || encoding.Explode != nil):
			if err := marshalFormStyled(field, result, tag, encoding); err != nil {
				return nil, err
			}
		default:
			if err := marshalFormImpl(field, result, tag); err != nil {
				return nil, err
			}
		}
	}
	return result, nil
}

// formData is the form which a body is bound from: its values, its files,
// and an index of their keys.
//
// A nested array, map or set of additional properties is found by the keys
// which start with its name. Looking through every key of the form for those
// made each element of an array pay for the whole request, so binding took
// time in proportion to the square of its size. The keys are sorted once
// instead, the first time they are needed, and the ones under a name are then
// a range which a binary search finds.
type formData struct {
	values map[string][]string
	files  map[string][]*multipart.FileHeader

	keys    []string
	indexed bool
}

// bracketed yields what the keys under name hold in their first bracket: the
// indexes of name[0] and name[1], or the properties of name[a][x] and name[b].
// Each is yielded once, however many keys share it, in sorted order.
func (f *formData) bracketed(name string) iter.Seq[string] {
	return func(yield func(string) bool) {
		if !f.indexed {
			f.keys = make([]string, 0, len(f.values)+len(f.files))
			for key := range f.values {
				f.keys = append(f.keys, key)
			}
			for key := range f.files {
				f.keys = append(f.keys, key)
			}
			slices.Sort(f.keys)
			f.indexed = true
		}

		// The keys which share a bracket share a prefix, name[inner], so
		// they are next to each other, and a repeat is always of the last
		// one yielded.
		prefix := name + "["
		start, _ := slices.BinarySearch(f.keys, prefix)
		last, yielded := "", false
		for _, key := range f.keys[start:] {
			if !strings.HasPrefix(key, prefix) {
				return
			}
			inner, ok := bracketedKey(key, name)
			if !ok || (yielded && inner == last) {
				continue
			}
			if !yield(inner) {
				return
			}
			last, yielded = inner, true
		}
	}
}

// parsesFormValue reports whether a type is read from a single form value,
// whatever it is made of: a time, a date, or a type which parses itself as a
// Binder or an encoding.TextUnmarshaler. Without this a struct such as
// types.Date would be taken for an object, and a slice such as net.IP for an
// array.
func parsesFormValue(t reflect.Type) bool {
	ptr := reflect.PointerTo(t)
	return ptr.Implements(reflect.TypeFor[Binder]()) ||
		ptr.Implements(reflect.TypeFor[encoding.TextUnmarshaler]()) ||
		t.ConvertibleTo(reflect.TypeFor[time.Time]()) ||
		t.ConvertibleTo(reflect.TypeFor[types.Date]())
}

// bracketedKey returns what a form key holds between "name[" and the "]"
// which closes it: the index of name[2], or the property of name[key][sub].
// It reports false for any other key, including one whose bracket is never
// closed.
func bracketedKey(key, name string) (string, bool) {
	rest, ok := strings.CutPrefix(key, name+"[")
	if !ok {
		return "", false
	}
	inner, _, ok := strings.Cut(rest, "]")
	return inner, ok
}

func bindFormImpl(v reflect.Value, data *formData, name string) (bool, error) {
	form, files := data.values, data.files
	var hasData bool

	// A type which is a single value binds from the plain key. Only when
	// that is absent is it looked at as the array, object or map it is made
	// of, which is how MarshalForm used to write such a type.
	switch v.Kind() {
	case reflect.Slice, reflect.Struct, reflect.Map:
		if value := form[name]; len(value) != 0 && parsesFormValue(v.Type()) {
			return true, BindStringToObject(value[0], v.Addr().Interface())
		}
	}

	switch v.Kind() {
	case reflect.Interface:
		// A destination which the caller put behind the interface is bound
		// as what it is.
		if !v.IsNil() && v.Elem().Kind() == reflect.Pointer {
			return bindFormImpl(v.Elem(), data, name)
		}
		// Otherwise there is no type to say what an array or an object
		// would bind to, so only a single value can be read, and
		// BindStringToObject decides what an interface holds.
		if value := form[name]; len(value) != 0 {
			return true, BindStringToObject(value[0], v.Addr().Interface())
		}
		return false, nil
	case reflect.Pointer:
		ptrData := v.Elem()
		if !ptrData.IsValid() {
			ptrData = reflect.New(v.Type().Elem())
		}
		ptrHasData, err := bindFormImpl(ptrData, data, name)
		if err == nil && ptrHasData && !v.Elem().IsValid() {
			v.Set(ptrData)
		}
		return ptrHasData, err
	case reflect.Slice:
		if files := append(files[name], files[name+"[]"]...); len(files) != 0 {
			if _, ok := v.Interface().([]types.File); ok {
				result := make([]types.File, len(files))
				for i, file := range files {
					result[i].InitFromMultipart(file)
				}
				v.Set(reflect.ValueOf(result))
				hasData = true
			}
		}
		indexedElementsCount, err := indexedElementsCount(data, name)
		if err != nil {
			return false, err
		}
		items := append(form[name], form[name+"[]"]...)
		if indexedElementsCount+len(items) != 0 {
			result := reflect.MakeSlice(v.Type(), indexedElementsCount+len(items), indexedElementsCount+len(items))
			for i := 0; i < indexedElementsCount; i++ {
				if _, err := bindFormImpl(result.Index(i), data, fmt.Sprintf("%s[%v]", name, i)); err != nil {
					return false, err
				}
			}
			for i, item := range items {
				if err := BindStringToObject(item, result.Index(indexedElementsCount+i).Addr().Interface()); err != nil {
					return false, err
				}
			}
			v.Set(result)
			hasData = true
		}
	case reflect.Struct:
		if files := files[name]; len(files) != 0 {
			if file, ok := v.Interface().(types.File); ok {
				file.InitFromMultipart(files[0])
				v.Set(reflect.ValueOf(file))
				return true, nil
			}
		}
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i)
			tag := formFieldTag(field)
			if field.Name == "AdditionalProperties" && field.Type.Kind() == reflect.Map && tag == "-" {
				additionalPropertiesHasData, err := bindAdditionalProperties(v.Field(i), v, data, name)
				if err != nil {
					return false, err
				}
				hasData = hasData || additionalPropertiesHasData
			}
			if !v.Field(i).CanInterface() || tag == "-" {
				continue
			}
			tag = strings.Split(tag, ",")[0] // extract the name of the tag
			fieldHasData, err := bindFormImpl(v.Field(i), data, fmt.Sprintf("%s[%s]", name, tag))
			if err != nil {
				return false, err
			}
			hasData = hasData || fieldHasData
		}
		return hasData, nil
	case reflect.Map:
		// A bool-keyed map (such as nullable.Nullable[T], which is
		// map[bool]T) is treated as a nullable wrapper: bind the inner type
		// and store the result under map[true]. An absent field stays as
		// the zero (unspecified) map.
		if v.Type().Key().Kind() == reflect.Bool {
			valuePtr := reflect.New(v.Type().Elem())
			valueHasData, err := bindFormImpl(valuePtr.Elem(), data, name)
			if err != nil {
				return false, err
			}
			if valueHasData {
				newMap := reflect.MakeMap(v.Type())
				newMap.SetMapIndex(reflect.ValueOf(true), valuePtr.Elem())
				v.Set(newMap)
				return true, nil
			}
			return false, nil
		}
		return bindFormMap(v, data, name)
	default:
		value := form[name]
		if len(value) != 0 {
			return true, BindStringToObject(value[0], v.Addr().Interface())
		}
	}
	return hasData, nil
}

// indexedElementsCount returns how many elements of an array the form names
// by index, as name[0], name[1] and so on.
//
// The indexes have to run from zero without a gap. The array is as long as
// its highest index says, so a form which could skip indexes could ask for
// an array of any length with a single key. Without gaps the array is never
// longer than the number of keys which were sent for it.
// BindFormAllowsArrayGaps gives that up, and takes the highest index at its
// word.
//
// Only an index as strconv.Itoa writes it counts. Any other key, such as
// name[-1] or name[01], is not read as an element.
func indexedElementsCount(data *formData, name string) (int, error) {
	indexes := map[int]struct{}{}
	highest := -1
	for str := range data.bracketed(name) {
		if idx, err := strconv.Atoi(str); err == nil && idx >= 0 && strconv.Itoa(idx) == str {
			indexes[idx] = struct{}{}
			highest = max(highest, idx)
		}
	}
	if BindFormAllowsArrayGaps {
		return highest + 1, nil
	}
	for i := range len(indexes) {
		if _, ok := indexes[i]; !ok {
			return 0, fmt.Errorf("form array '%s' has no element at index %d: indexes must run from 0 without gaps", name, i)
		}
	}
	return len(indexes), nil
}

func bindAdditionalProperties(additionalProperties reflect.Value, parentStruct reflect.Value, data *formData, name string) (bool, error) {
	hasData := false
	valueType := additionalProperties.Type().Elem()

	// store all fixed properties in a set
	fieldsSet := make(map[string]struct{})
	for i := 0; i < parentStruct.NumField(); i++ {
		tag := formFieldTag(parentStruct.Type().Field(i))
		if !parentStruct.Field(i).CanInterface() || tag == "-" {
			continue
		}
		tag = strings.Split(tag, ",")[0]
		fieldsSet[tag] = struct{}{}
	}

	result := reflect.MakeMap(additionalProperties.Type())
	for key := range data.bracketed(name) {
		if _, ok := fieldsSet[key]; ok {
			continue
		}
		value := reflect.New(valueType)
		ptrHasData, err := bindFormImpl(value, data, fmt.Sprintf("%s[%s]", name, key))
		if err != nil {
			return false, err
		}
		result.SetMapIndex(reflect.ValueOf(key), value.Elem())
		hasData = hasData || ptrHasData
	}
	if hasData {
		additionalProperties.Set(result)
	}
	return hasData, nil
}

// bindFormMap binds form (and file) entries of the form `name[key]=value`
// into a generic map[K]V destination. It is reached from bindFormImpl for
// non-bool-keyed maps; the bool-keyed case is handled separately as a
// nullable wrapper.
func bindFormMap(v reflect.Value, data *formData, name string) (bool, error) {
	keyType := v.Type().Key()
	valueType := v.Type().Elem()
	result := reflect.MakeMap(v.Type())
	hasData := false

	for innerKey := range data.bracketed(name) {
		keyPtr := reflect.New(keyType)
		if err := BindStringToObject(innerKey, keyPtr.Interface()); err != nil {
			return false, err
		}
		valuePtr := reflect.New(valueType)
		innerHasData, err := bindFormImpl(valuePtr.Elem(), data, fmt.Sprintf("%s[%s]", name, innerKey))
		if err != nil {
			return false, err
		}
		if innerHasData {
			result.SetMapIndex(keyPtr.Elem(), valuePtr.Elem())
			hasData = true
		}
	}

	if hasData {
		v.Set(result)
	}
	return hasData, nil
}

// formValueText returns the text of a value which is written as a single
// form value, whatever it is made of: a time, a date, a UUID, or, unless
// textMarshaler is false, a type which marshals itself as text. It is the
// counterpart of parsesFormValue.
func formValueText(v reflect.Value, name string, textMarshaler bool) (string, bool, error) {
	value := v.Interface()
	if str, ok := marshalKnownTypes(value); ok {
		return str, true, nil
	}
	if !textMarshaler {
		return "", false, nil
	}
	tm, ok := value.(encoding.TextMarshaler)
	if !ok && v.CanAddr() {
		tm, ok = v.Addr().Interface().(encoding.TextMarshaler)
	}
	if !ok {
		return "", false, nil
	}
	b, err := tm.MarshalText()
	if err != nil {
		return "", false, fmt.Errorf("error marshaling '%s' as text: %w", name, err)
	}
	return string(b), true, nil
}

// nullableValue returns what a nullable wrapper holds. The wrapper is a
// bool-keyed map, such as nullable.Nullable[T], whose value is under the true
// key. ok is false when it is null or unspecified, neither of which has a
// form serialization.
func nullableValue(v reflect.Value) (held reflect.Value, ok bool) {
	held = v.MapIndex(reflect.ValueOf(true).Convert(v.Type().Key()))
	return held, held.IsValid()
}

func marshalFormImpl(v reflect.Value, result url.Values, name string) error {
	switch v.Kind() {
	case reflect.Pointer, reflect.Interface:
		if v.IsNil() {
			return nil
		}
		return marshalFormImpl(v.Elem(), result, name)
	case reflect.Slice, reflect.Array, reflect.Struct, reflect.Map:
		// A type which is a single value is written as one, rather than as
		// the array, object or map it is made of.
		text, ok, err := formValueText(v, name, !MarshalFormIgnoresTextMarshaler)
		if err != nil {
			return err
		}
		if ok {
			result[name] = append(result[name], text)
			return nil
		}
	}

	switch v.Kind() {
	case reflect.Slice:
		for i := 0; i < v.Len(); i++ {
			if err := marshalFormImpl(v.Index(i), result, fmt.Sprintf("%s[%v]", name, i)); err != nil {
				return err
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i)
			tag := formFieldTag(field)
			if field.Name == "AdditionalProperties" && field.Type.Kind() == reflect.Map && tag == "-" {
				if err := marshalFormMap(v.Field(i), result, name); err != nil {
					return err
				}
				continue
			}
			if !v.Field(i).CanInterface() || tag == "-" {
				continue
			}
			tag = strings.Split(tag, ",")[0] // extract the name of the tag
			if err := marshalFormImpl(v.Field(i), result, fmt.Sprintf("%s[%s]", name, tag)); err != nil {
				return err
			}
		}
	case reflect.Map:
		if v.Type().Key().Kind() == reflect.Bool {
			if held, ok := nullableValue(v); ok {
				return marshalFormImpl(held, result, name)
			}
			return nil
		}
		return marshalFormMap(v, result, name)
	default:
		result[name] = append(result[name], fmt.Sprint(v.Interface()))
	}
	return nil
}

// marshalFormMap writes each entry of a map as name[key]=value, which is how
// bindFormMap and bindAdditionalProperties read one.
func marshalFormMap(v reflect.Value, result url.Values, name string) error {
	iter := v.MapRange()
	for iter.Next() {
		if err := marshalFormImpl(iter.Value(), result, fmt.Sprintf("%s[%v]", name, iter.Key().Interface())); err != nil {
			return err
		}
	}
	return nil
}

func formStyleAndExplode(enc RequestBodyEncoding) (string, bool) {
	style := enc.Style
	if style == "" {
		style = "form"
	}
	explode := style == "form"
	if enc.Explode != nil {
		explode = *enc.Explode
	}
	return style, explode
}

func formStyleSeparator(style string) string {
	switch style {
	case "form":
		return ","
	case "spaceDelimited":
		return " "
	case "pipeDelimited":
		return "|"
	default:
		return ""
	}
}

// marshalFormStyled writes one top-level property according to the style and
// explode of its encoding. See MarshalForm.
func marshalFormStyled(v reflect.Value, result url.Values, name string, enc RequestBodyEncoding) error {
	style, explode := formStyleAndExplode(enc)
	if style == "deepObject" {
		// The bracketed default is the deepObject serialization.
		return marshalFormImpl(v, result, name)
	}
	separator := formStyleSeparator(style)
	if separator == "" {
		return fmt.Errorf("unsupported style '%s' for form property '%s'", style, name)
	}

	// The property is what its optional pointer or nullable wrapper holds,
	// and one which holds nothing is not written.
	for {
		switch {
		case v.Kind() == reflect.Pointer || v.Kind() == reflect.Interface:
			if v.IsNil() {
				return nil
			}
			v = v.Elem()
			continue
		case v.Kind() == reflect.Map && v.Type().Key().Kind() == reflect.Bool:
			held, ok := nullableValue(v)
			if !ok {
				return nil
			}
			v = held
			continue
		}
		break
	}
	value := v.Interface()

	// Types which serialize to a single string are primitives, whatever
	// their kind.
	text, ok, err := formValueText(v, name, true)
	if err != nil {
		return err
	}
	if ok {
		result[name] = append(result[name], text)
		return nil
	}

	var fieldDict map[string]string
	switch v.Kind() {
	case reflect.Slice:
		parts := make([]string, v.Len())
		for i := range parts {
			if parts[i], err = primitiveToString(v.Index(i).Interface()); err != nil {
				return fmt.Errorf("error formatting '%s': %w", name, err)
			}
		}
		if explode {
			result[name] = append(result[name], parts...)
		} else {
			result[name] = append(result[name], strings.Join(parts, separator))
		}
		return nil
	case reflect.Struct:
		// A struct with a Marshaler, such as one with additional properties,
		// is styled from its JSON form.
		if m, ok := value.(json.Marshaler); ok {
			buf, err := m.MarshalJSON()
			if err != nil {
				return fmt.Errorf("failed to marshal '%s' to JSON: %w", name, err)
			}
			d := json.NewDecoder(bytes.NewReader(buf))
			d.UseNumber()
			var decoded interface{}
			if err := d.Decode(&decoded); err != nil {
				return fmt.Errorf("failed to unmarshal JSON for '%s': %w", name, err)
			}
			return marshalFormStyled(reflect.ValueOf(&decoded).Elem(), result, name, enc)
		}
		fieldDict, err = structFieldDict(name, value)
	case reflect.Map:
		fieldDict, err = mapFieldDict(name, value)
	default:
		str, err := primitiveToString(value)
		if err != nil {
			return fmt.Errorf("error formatting '%s': %w", name, err)
		}
		result[name] = append(result[name], str)
		return nil
	}
	if err != nil {
		return err
	}

	// An exploded object contributes each property as a field of its own.
	keys := sortedKeys(fieldDict)
	if explode {
		for _, k := range keys {
			result[k] = append(result[k], fieldDict[k])
		}
		return nil
	}
	parts := make([]string, 0, 2*len(keys))
	for _, k := range keys {
		parts = append(parts, k, fieldDict[k])
	}
	result[name] = append(result[name], strings.Join(parts, separator))
	return nil
}
