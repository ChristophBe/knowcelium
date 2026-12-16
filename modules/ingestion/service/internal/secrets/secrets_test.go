package secrets

import (
	"bytes"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
)

func testBox(t *testing.T, fill byte) *Box {
	t.Helper()
	b, err := New(bytes.Repeat([]byte{fill}, KeySize))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestRoundTripAndNoPlaintextInCiphertext(t *testing.T) {
	b := testBox(t, 1)
	enc, err := b.Encrypt([]byte("hunter2-token"), []byte("row-1"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(enc, []byte("hunter2")) {
		t.Error("the ciphertext contains the plaintext")
	}
	again, _ := b.Encrypt([]byte("hunter2-token"), []byte("row-1"))
	if bytes.Equal(enc, again) {
		t.Error("two encryptions of one value are equal: the nonce is not random")
	}
	got, err := b.Decrypt(enc, []byte("row-1"))
	if err != nil || string(got) != "hunter2-token" {
		t.Errorf("Decrypt = %q, %v", got, err)
	}
}

func TestDecryptRefusesWrongKeyContextAndDamage(t *testing.T) {
	enc, _ := testBox(t, 1).Encrypt([]byte("x"), []byte("a"))
	damaged := bytes.Clone(enc)
	damaged[len(damaged)-1] ^= 1
	tests := map[string]struct {
		box  *Box
		data []byte
		ctx  string
	}{
		"another key":     {testBox(t, 2), enc, "a"},
		"another context": {testBox(t, 1), enc, "b"},
		"damaged":         {testBox(t, 1), damaged, "a"},
		"too short":       {testBox(t, 1), []byte{1, 2}, "a"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := tt.box.Decrypt(tt.data, []byte(tt.ctx)); !errors.Is(err, ErrDecrypt) {
				t.Errorf("err = %v, want ErrDecrypt", err)
			}
		})
	}
}

func TestParseKey(t *testing.T) {
	good := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, KeySize))
	if key, err := ParseKey(" " + good + "\n"); err != nil || len(key) != KeySize {
		t.Errorf("ParseKey(good) = %d bytes, %v", len(key), err)
	}
	if _, err := ParseKey(strings.TrimRight(good, "=")); err != nil {
		t.Errorf("unpadded: %v", err)
	}
	for _, bad := range []string{"", "short", base64.StdEncoding.EncodeToString([]byte("sixteen bytes!!!")), "not base64 !!!"} {
		if _, err := ParseKey(bad); err == nil {
			t.Errorf("ParseKey(%q) succeeded", bad)
		}
	}
	if _, err := New([]byte("short")); err == nil {
		t.Error("New accepted a short key")
	}
}
