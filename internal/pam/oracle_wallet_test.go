package pam

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"testing"
	"time"
)

func testCert(t *testing.T, cn string, isCA bool, parent *x509.Certificate, parentKey *ecdsa.PrivateKey) (*x509.Certificate, *ecdsa.PrivateKey, []byte) {
	t.Helper()
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), Subject: pkix.Name{CommonName: cn},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour),
		IsCA: isCA, BasicConstraintsValid: true,
	}
	if parent == nil {
		parent, parentKey = tmpl, key
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, parent, &key.PublicKey, parentKey)
	if err != nil {
		t.Fatal(err)
	}
	c, _ := x509.ParseCertificate(der)
	return c, key, der
}

func TestParsePEMWallet(t *testing.T) {
	root, rootKey, _ := testCert(t, "root", true, nil, nil)
	// Intermediate without the CA flag: still the issuer of the client certificate.
	ca, caKey, caDER := testCert(t, "proxy CA", false, root, rootKey)
	_, key, leafDER := testCert(t, "user@tenant", false, ca, caKey)
	_, _, otherDER := testCert(t, "other root", true, nil, nil)
	keyDER, _ := x509.MarshalPKCS8PrivateKey(key)
	// CA first, as a wallet may list it: the client certificate is the key's.
	data := append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})...)
	data = append(data, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: otherDER})...)
	data = append(data, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER})...)
	w, err := parsePEMWallet(data)
	if err != nil {
		t.Fatal(err)
	}
	if w.Certificate.Leaf.Subject.CommonName != "user@tenant" || len(w.Certificate.Certificate) != 2 {
		t.Fatalf("client certificate: %v, chain %d", w.Certificate.Leaf.Subject, len(w.Certificate.Certificate))
	}
	if c, _ := x509.ParseCertificate(w.Certificate.Certificate[1]); c.Subject.CommonName != "proxy CA" {
		t.Fatalf("chain: %v", c.Subject)
	}
	if len(w.CAs) != 2 || w.CAs[0].Subject.CommonName != "proxy CA" {
		t.Fatalf("CAs: %v", w.CAs)
	}

	for name, bad := range map[string][]byte{
		"no key":    pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}),
		"encrypted": append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leafDER}), pem.EncodeToMemory(&pem.Block{Type: "ENCRYPTED PRIVATE KEY", Bytes: []byte{1}})...),
		"mismatch":  append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER})...),
		"empty":     nil,
	} {
		if _, err := parsePEMWallet(bad); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
