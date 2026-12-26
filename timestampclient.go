package cera

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"time"

	"github.com/timzifer/cera/internal/cms"
)

type timestampImprint struct {
	Algorithm pkix.AlgorithmIdentifier
	Digest    []byte
}
type timestampRequest struct {
	Version int
	Imprint timestampImprint
	Nonce   *big.Int
	CertReq bool
}

// TimestampClient builds a timestamp function for a caller-supplied transport.
// send exchanges a DER RFC 3161 request for a response or bare token. The
// response must bind this nonce and digest and chain to roots. The function
// does not check revocation. No network requests are made by cera itself.
func TimestampClient(roots *x509.CertPool, send func(context.Context, []byte) ([]byte, error)) TimestampFunc {
	return func(ctx context.Context, digest []byte) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if roots == nil || send == nil || len(digest) != sha256.Size {
			return nil, errors.New("cera: missing timestamp roots, transport or digest")
		}
		nonce, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 160))
		if err != nil {
			return nil, err
		}
		req, err := asn1.Marshal(timestampRequest{1, timestampImprint{pkix.AlgorithmIdentifier{Algorithm: asn1.ObjectIdentifier{2, 16, 840, 1, 101, 3, 4, 2, 1}, Parameters: asn1.NullRawValue}, digest}, nonce, true})
		if err != nil {
			return nil, err
		}
		resp, err := send(ctx, req)
		if err != nil {
			return nil, err
		}
		token, err := cms.Token(resp)
		if err != nil {
			return nil, err
		}
		if err := cms.Stamps(token, digest); err != nil {
			return nil, err
		}
		ts, err := cms.ParseTimestamp(token)
		if err != nil {
			return nil, err
		}
		var info struct {
			Version  int
			Policy   asn1.ObjectIdentifier
			Imprint  timestampImprint
			Serial   *big.Int
			Time     time.Time `asn1:"generalized"`
			Accuracy struct {
				Seconds int `asn1:"optional"`
				Millis  int `asn1:"optional,tag:0"`
				Micros  int `asn1:"optional,tag:1"`
			} `asn1:"optional"`
			Ordering bool `asn1:"optional"`
			Nonce    *big.Int
		}
		if rest, err := asn1.Unmarshal(ts.Signed.Content, &info); err != nil || len(rest) != 0 || info.Version != 1 || info.Nonce == nil || nonce.Cmp(info.Nonce) != 0 {
			return nil, errors.New("cera: timestamp request nonce mismatch")
		}
		signer := ts.Signed.Signer
		if signer == nil || !slices.Equal(signer.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageTimeStamping}) || len(signer.UnknownExtKeyUsage) > 0 || !slices.ContainsFunc(signer.Extensions, func(e pkix.Extension) bool { return e.Id.Equal(asn1.ObjectIdentifier{2, 5, 29, 37}) && e.Critical }) {
			return nil, errors.New("cera: timestamp requires a dedicated TSA certificate")
		}
		inter := x509.NewCertPool()
		for _, cert := range ts.Signed.Certificates {
			inter.AddCert(cert)
		}
		if _, err := signer.Verify(x509.VerifyOptions{Roots: roots, Intermediates: inter, CurrentTime: ts.Time, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageTimeStamping}}); err != nil {
			return nil, fmt.Errorf("cera: timestamp chain: %w", err)
		}
		return token, ctx.Err()
	}
}

// ParseValidationPEM accepts only certificates, CRLs and OCSP responses.
// Parsing is structural. Signature.Verify evaluates their relevance and trust.
func ParseValidationPEM(data []byte) (Validation, error) {
	var v Validation
	for count := 0; ; count++ {
		data = bytes.TrimSpace(data)
		if count > 0 && len(data) == 0 {
			return v, nil
		}
		if count >= maxValidationItems || !bytes.HasPrefix(data, []byte("-----BEGIN ")) {
			return Validation{}, errors.New("cera: invalid validation PEM")
		}
		b, rest := pem.Decode(data)
		if b == nil || len(b.Headers) > 0 || bytes.Count(data[:len(data)-len(rest)], []byte("-----BEGIN ")) != 1 {
			return Validation{}, errors.New("cera: malformed validation PEM")
		}
		data = rest
		switch b.Type {
		case "CERTIFICATE":
			cert, err := x509.ParseCertificate(b.Bytes)
			if err != nil {
				return Validation{}, err
			}
			v.Certificates = append(v.Certificates, cert)
		case "OCSP RESPONSE":
			if _, err := cms.ParseOCSP(b.Bytes); err != nil {
				return Validation{}, err
			}
			v.OCSPs = append(v.OCSPs, b.Bytes)
		case "X509 CRL":
			if _, err := x509.ParseRevocationList(b.Bytes); err != nil {
				return Validation{}, err
			}
			v.CRLs = append(v.CRLs, b.Bytes)
		default:
			return Validation{}, errors.New("cera: expected certificate, CRL or OCSP response")
		}
	}
}
