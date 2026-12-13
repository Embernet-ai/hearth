// storesign signs a chart archive for the EmberNet App Store: an ML-DSA-87 signature over a statement that names the chart, its version and the
// SHA-256 of the archive, written beside the archive as <archive>.sig. The dashboard installs a chart only with a signature from its trusted key
// (internal/pkgsign in industrial-dashboard), and looks for the file beside the archive as well as in the signer's own site.
//
//	STORE_SIGNING_KEY=<seed in hex> storesign sign -name N -version V -archive A.tgz [-out A.tgz.sig]
//	STORE_SIGNING_KEY=<seed in hex> storesign pub          # the public key in hex, to check it is the key the dashboard trusts
//
// The statement and the context are the ones homefire-assistant's homefire-sign makes, byte for byte in layout.
package main

import (
	"crypto/mldsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
)

const context = "homefire-package/1"

type statement struct {
	Format  string    `json:"format"`
	Name    string    `json:"name"`
	Version string    `json:"version"`
	SHA256  string    `json:"sha256"`
	Issued  time.Time `json:"issued"`
}

type signature struct {
	Statement string `json:"statement"`
	Sig       string `json:"sig"`
	KeyID     string `json:"keyid"`
}

func key() (*mldsa.PrivateKey, error) {
	seed, err := hex.DecodeString(strings.TrimSpace(os.Getenv("STORE_SIGNING_KEY")))
	if err != nil || len(seed) == 0 {
		return nil, fmt.Errorf("STORE_SIGNING_KEY is not a seed in hex")
	}
	return mldsa.NewPrivateKey(mldsa.MLDSA87(), seed)
}

func keyID(pub *mldsa.PublicKey) string {
	h := sha256.Sum256(pub.Bytes())
	return hex.EncodeToString(h[:8])
}

func sign(k *mldsa.PrivateKey, name, version string, pkg []byte, now time.Time) (signature, error) {
	sum := sha256.Sum256(pkg)
	st, _ := json.Marshal(statement{Format: context, Name: name, Version: version, SHA256: hex.EncodeToString(sum[:]), Issued: now.UTC()})
	sig, err := k.Sign(nil, st, &mldsa.Options{Context: context})
	if err != nil {
		return signature{}, err
	}
	return signature{Statement: base64.StdEncoding.EncodeToString(st), Sig: base64.StdEncoding.EncodeToString(sig), KeyID: keyID(k.PublicKey())}, nil
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: storesign sign|pub")
		os.Exit(2)
	}
	k, err := key()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	switch os.Args[1] {
	case "pub":
		fmt.Println(hex.EncodeToString(k.PublicKey().Bytes()))
	case "sign":
		fs := flag.NewFlagSet("sign", flag.ExitOnError)
		name := fs.String("name", "", "chart name")
		version := fs.String("version", "", "chart version")
		archive := fs.String("archive", "", "the .tgz")
		out := fs.String("out", "", "where to write the signature (default <archive>.sig)")
		_ = fs.Parse(os.Args[2:])
		if *name == "" || *version == "" || *archive == "" {
			fmt.Fprintln(os.Stderr, "-name, -version and -archive are required")
			os.Exit(2)
		}
		pkg, err := os.ReadFile(*archive)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		s, err := sign(k, *name, *version, pkg, time.Now())
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		o := *out
		if o == "" {
			o = *archive + ".sig"
		}
		b, _ := json.Marshal(s)
		if err := os.WriteFile(o, append(b, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fmt.Printf("signed %s %s, key %s\n", *name, *version, s.KeyID)
	default:
		fmt.Fprintln(os.Stderr, "usage: storesign sign|pub")
		os.Exit(2)
	}
}
