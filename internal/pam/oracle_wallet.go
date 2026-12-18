package pam

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"path"
	"strings"

	"privsock/internal/i18n"
)

// Oracle through the PAM database proxy: the proxy authenticates the client
// with a short-lived certificate (mutual TLS), delivered as an Oracle wallet
// by the same endpoint as the MFA caching password. The PEM form of the
// wallet is asked for and kept in memory (the SDK only writes it to a file).

const acquireSSOTokenRoute = "/api/adb/sso/acquire"

// OracleWallet is the client certificate of the MFA caching wallet, with the
// other certificates of the wallet (authorities of the proxy).
type OracleWallet struct {
	Certificate tls.Certificate
	CAs         []*x509.Certificate
}

// oracleWalletToken asks for a short-lived wallet: walletType PEM (the
// ewallet.pem text) or SSO (a ZIP of an auto-login wallet, cwallet.sso…).
// Returns the decoded content of the token field.
func (c *Client) oracleWalletToken(walletType, field string) ([]byte, error) {
	if _, err := c.currentToken(); err != nil {
		return nil, err
	}
	resp, err := c.sso.ISPClient().Post(context.Background(), acquireSSOTokenRoute, map[string]any{
		"token_type":       "oracle_wallet",
		"service":          "DPA-DB",
		"token_parameters": map[string]any{"walletType": walletType},
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK {
		return nil, i18n.Errorf("pam.oracle_wallet_failed", i18n.Tf("pam.http_status", resp.StatusCode))
	}
	var result struct {
		Token map[string]any `json:"token"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, i18n.Errorf("pam.oracle_wallet_failed", err)
	}
	enc, _ := result.Token[field].(string)
	if enc == "" {
		return nil, i18n.Errorf("pam.oracle_wallet_failed", i18n.Tf("pam.oracle_wallet_missing_field", field))
	}
	data, err := base64.StdEncoding.DecodeString(enc)
	if err != nil {
		return nil, i18n.Errorf("pam.oracle_wallet_failed", err)
	}
	return data, nil
}

// MFACachingOracleWallet returns the short-lived client certificate of the
// Oracle proxy (database tab).
func (c *Client) MFACachingOracleWallet() (*OracleWallet, error) {
	data, err := c.oracleWalletToken("PEM", "pem_wallet")
	if err != nil {
		return nil, err
	}
	return parsePEMWallet(data)
}

// MFACachingOracleWalletFiles returns the files of the short-lived auto-login
// wallet (cwallet.sso…), for the Oracle command-line clients.
func (c *Client) MFACachingOracleWalletFiles() (map[string][]byte, error) {
	data, err := c.oracleWalletToken("SSO", "wallet")
	if err != nil {
		return nil, err
	}
	return unzipFiles(data)
}

// unzipFiles returns the files of a ZIP archive (base names).
func unzipFiles(data []byte) (map[string][]byte, error) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, i18n.Errorf("pam.oracle_wallet_failed", err)
	}
	out := map[string][]byte{}
	for _, f := range zr.File {
		name := path.Base(f.Name)
		if f.FileInfo().IsDir() || f.UncompressedSize64 > 4<<20 || name == "." || name == "/" {
			continue
		}
		r, err := f.Open()
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(r, 4<<20))
		_ = r.Close()
		out[name] = b
	}
	return out, nil
}

// parsePEMWallet reads an ewallet.pem: the private key, its certificate and
// the other certificates (chain, trusted authorities).
func parsePEMWallet(data []byte) (*OracleWallet, error) {
	var certs []*x509.Certificate
	var rawCerts [][]byte
	var keyDER []byte
	var keyType string
	for rest := data; ; {
		var b *pem.Block
		b, rest = pem.Decode(rest)
		if b == nil {
			break
		}
		switch {
		case b.Type == "CERTIFICATE":
			if c, err := x509.ParseCertificate(b.Bytes); err == nil {
				certs = append(certs, c)
				rawCerts = append(rawCerts, b.Bytes)
			}
		case b.Type == "ENCRYPTED PRIVATE KEY":
			return nil, i18n.Errorf("pam.oracle_wallet_failed", i18n.T("pam.oracle_wallet_encrypted_key"))
		case strings.HasSuffix(b.Type, "PRIVATE KEY") && keyDER == nil:
			keyDER, keyType = b.Bytes, b.Type
		}
	}
	if keyDER == nil || len(certs) == 0 {
		return nil, i18n.Errorf("pam.oracle_wallet_failed", i18n.T("pam.oracle_wallet_no_certificate"))
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: keyType, Bytes: keyDER})
	// The client certificate is the one of the private key; its chain follows
	// the issuers among the other certificates (whatever their CA flag),
	// which are also trusted as authorities of the proxy.
	for i := range certs {
		pair, err := tls.X509KeyPair(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: rawCerts[i]}), keyPEM)
		if err != nil {
			continue
		}
		w := &OracleWallet{}
		for j, c := range certs {
			if j != i {
				w.CAs = append(w.CAs, c)
			}
		}
		used := map[int]bool{i: true}
		for cur := certs[i]; ; {
			next := -1
			for j, c := range certs {
				if !used[j] && bytes.Equal(c.RawSubject, cur.RawIssuer) && !bytes.Equal(c.RawSubject, c.RawIssuer) {
					next = j
					break
				}
			}
			if next < 0 {
				break
			}
			used[next] = true
			pair.Certificate = append(pair.Certificate, rawCerts[next])
			cur = certs[next]
		}
		pair.Leaf = certs[i]
		w.Certificate = pair
		return w, nil
	}
	return nil, i18n.Errorf("pam.oracle_wallet_failed", i18n.T("pam.oracle_wallet_key_mismatch"))
}
