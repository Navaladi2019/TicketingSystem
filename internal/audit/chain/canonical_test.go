package chain

import (
	"errors"
	"testing"
)

func TestCanonicalJSON(t *testing.T) {
	for in, want := range map[string]string{
		// The samples of RFC 8785 §3.2.2 and §3.2.3.
		`{"numbers":[333333333.33333329,1E30,4.50,2e-3,0.000000000000000000000000001],"string":"\u20ac$\u000F\u000aA'\u0042\u0022\u005c\\\"\/","literals":[null,true,false]}`: `{"literals":[null,true,false],"numbers":[333333333.3333333,1e+30,4.5,0.002,1e-27],"string":"€$\u000f\nA'B\"\\\\\"/"}`,
		`{"\u20ac":1,"\r":2,"\ufb33":3,"1":4,"\ud83d\ude00":5,"\u0080":6,"\u00f6":7}`:                                                                                         "{\"\\r\":2,\"1\":4,\"\u0080\":6,\"ö\":7,\"€\":1,\"😀\":5,\"\ufb33\":3}",
		`[1, 1.0, 1e0, -0, -0.0, 1e21, 1e20, 1e-6, 1e-7, 5e-324, 9007199254740993]`:                                                                                           `[1,1,1,0,0,1e+21,100000000000000000000,0.000001,1e-7,5e-324,9007199254740992]`,
		` null `: `null`, `{}`: `{}`, `[]`: `[]`,
	} {
		if got, err := CanonicalJSON([]byte(in)); err != nil || string(got) != want {
			t.Errorf("%s\n got %s, %v\nwant %s", in, got, err, want)
		}
	}
	for in, want := range map[string]error{
		`{"a":1,"\u0061":2}`: ErrJSONDuplicateKey, `[{"a":{"b":1,"b":1}}]`: ErrJSONDuplicateKey, `1e400`: ErrJSONNumber, "\"\xff\"": ErrJSONText,
		``: ErrJSONSyntax, `{`: ErrJSONSyntax, `[1,]`: ErrJSONSyntax, `1 2`: ErrJSONSyntax, `{"a"}`: ErrJSONSyntax, `{"a":1]`: ErrJSONSyntax,
	} {
		if got, err := CanonicalJSON([]byte(in)); !errors.Is(err, want) {
			t.Errorf("%s: %s, %v; want %v", in, got, err, want)
		}
	}
}
