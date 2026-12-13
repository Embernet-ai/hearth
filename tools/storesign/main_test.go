package main

import (
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"
)

// What the dashboard does with a signature file (internal/pkgsign Trust.Verify): decode the statement and the signature, check the
// signature against the key and the context, and check the statement's digest against the bytes it downloaded.
func verify(pub *mldsa.PublicKey, pkg, file []byte) (statement, error) {
	var sf signature
	if err := json.Unmarshal(file, &sf); err != nil {
		return statement{}, err
	}
	st, _ := base64.StdEncoding.DecodeString(sf.Statement)
	sig, _ := base64.StdEncoding.DecodeString(sf.Sig)
	if err := mldsa.Verify(pub, st, sig, &mldsa.Options{Context: context}); err != nil {
		return statement{}, err
	}
	var s statement
	if err := json.Unmarshal(st, &s); err != nil {
		return s, err
	}
	sum := sha256.Sum256(pkg)
	if s.SHA256 != hex.EncodeToString(sum[:]) {
		return s, errDigest
	}
	return s, nil
}

type e string

func (x e) Error() string { return string(x) }

const errDigest = e("the signature is for different bytes")

func TestSignedArchiveVerifiesAndNamesTheChart(t *testing.T) {
	k, err := mldsa.GenerateKey(mldsa.MLDSA87())
	if err != nil {
		t.Fatal(err)
	}
	pkg := []byte("chart archive bytes")
	s, err := sign(k, "embernet-gpu", "0.2.0", pkg, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	file, _ := json.Marshal(s)
	st, err := verify(k.PublicKey(), pkg, file)
	if err != nil || st.Name != "embernet-gpu" || st.Version != "0.2.0" || st.Format != "homefire-package/1" {
		t.Fatalf("%+v %v", st, err)
	}
	if _, err := verify(k.PublicKey(), []byte("other bytes"), file); err == nil {
		t.Fatal("a signature for other bytes must not verify")
	}
	other, _ := mldsa.GenerateKey(mldsa.MLDSA87())
	if _, err := verify(other.PublicKey(), pkg, file); err == nil {
		t.Fatal("a signature from another key must not verify")
	}
}
