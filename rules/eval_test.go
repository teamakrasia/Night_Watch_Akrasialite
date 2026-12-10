package rules

import "testing"

func TestEvalOperators(t *testing.T) {
	// type mismatch => false for every operator except is_missing
	mismatch := []struct {
		op  string
		val any
		f   any
	}{
		{"eq", int64(1), true},
		{"neq", int64(1), true}, // mismatch means not comparable => false (not true)
		{"gt", int64(1), "1"},
		{"gte", int64(1), "1"},
		{"lt", int64(1), "1"},
		{"lte", int64(1), "1"},
		{"in", []any{int64(1)}, true},
		{"not_in", []any{int64(1)}, true}, // type mismatch => false
		{"contains_any", []any{"a"}, int64(1)},
	}
	for _, c := range mismatch {
		cond := Leaf("x", c.op, c.val)
		if Eval(cond, func(string) (any, bool) { return c.f, true }) {
			t.Fatalf("type mismatch should be false: op=%s val=%v fact=%v", c.op, c.val, c.f)
		}
	}

	// is_missing: absent or null => true; empty string is present.
	if !Eval(Leaf("x", "is_missing", nil), func(string) (any, bool) { return nil, false }) {
		t.Fatal("absent should be missing")
	}
	if Eval(Leaf("x", "is_missing", nil), func(string) (any, bool) { return "", true }) {
		t.Fatal("empty string is present")
	}
	if Eval(Leaf("x", "is_missing", nil), func(string) (any, bool) { return int64(0), true }) {
		t.Fatal("zero is present")
	}

	// booleans are not numbers
	if Eval(Leaf("x", "eq", int64(1)), func(string) (any, bool) { return true, true }) {
		t.Fatal("bool must not equal number")
	}
	if Eval(Leaf("x", "eq", true), func(string) (any, bool) { return int64(1), true }) {
		t.Fatal("number must not equal bool")
	}

	// empty lists
	if Eval(Leaf("x", "in", []any{}), func(string) (any, bool) { return "BD", true }) {
		t.Fatal("in empty is false")
	}
	if !Eval(Leaf("x", "not_in", []any{}), func(string) (any, bool) { return "BD", true }) {
		t.Fatal("not_in empty is true")
	}
	if Eval(Leaf("x", "contains_any", []any{}), func(string) (any, bool) { return "cash", true }) {
		t.Fatal("contains_any empty is false")
	}

	// contains_any case+NFC normalization
	if !Eval(Leaf("x", "contains_any", []any{"CASH"}), func(string) (any, bool) { return "send cash now", true }) {
		t.Fatal("contains_any case insensitive")
	}
	// Bengali composed/decomposed: U+09CB vs U+09C7+U+09BE
	if !Eval(Leaf("x", "contains_any", []any{"\u09CB"}), func(string) (any, bool) { return "x\u09C7\u09BEy", true }) {
		t.Fatal("contains_any NFC bengali")
	}
	// Canonically equivalent Latin text must match after full Unicode NFC.
	if !Eval(Leaf("x", "contains_any", []any{"é"}), func(string) (any, bool) { return "cafe\u0301", true }) {
		t.Fatal("contains_any NFC latin")
	}

	// empty string element matches any present string (spec)
	if !Eval(Leaf("x", "contains_any", []any{""}), func(string) (any, bool) { return "hello", true }) {
		t.Fatal("empty contains_any element matches present string")
	}

	// int64 range
	big := int64(9007199254740993) // > 2^53
	if !Eval(Leaf("x", "eq", big), func(string) (any, bool) { return big, true }) {
		t.Fatal("big int64 eq")
	}
	if !Eval(Leaf("x", "gt", int64(9007199254740992)), func(string) (any, bool) { return big, true }) {
		t.Fatal("big int64 gt")
	}
}
