package gaiacookies

import "encoding/json"

// keepFromJSON reads a JSON object of strings into kept, allow-listed names
// only. Every value is first held as a json.RawMessage (a []byte copy) and
// checked there, so only a valid allow-listed value ever becomes a string;
// all the copies are zeroed. The json error is never returned: it can quote
// the input. With a repeated key, encoding/json replaces the earlier
// RawMessage, and that earlier copy is never zeroed: the same leftover-copy
// residual as the strings (T8).
func keepFromJSON(kept map[string]string, text []byte) error {
	var object map[string]json.RawMessage
	defer func() {
		for _, raw := range object {
			clear(raw)
		}
		clear(object)
	}()
	if json.Unmarshal(text, &object) != nil || object == nil {
		return ErrNotJSONObject
	}
	for _, raw := range object {
		if len(raw) < 2 || raw[0] != '"' {
			return ErrNotJSONObject
		}
	}
	for key, raw := range object {
		name, ok := allowedName([]byte(key))
		if !ok {
			continue
		}
		// raw is a valid JSON string (Unmarshal checked it). Without a '\'
		// (excluded by validValue) its content is exactly its value, so the
		// value is checked as bytes before any string is made. An escaped
		// value (\u…) is dropped: browsers never write one in a cookie.
		if inner := raw[1 : len(raw)-1]; validValue(inner) {
			kept[name] = string(inner)
		}
	}
	return nil
}
