package cera

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"math/big"
	"testing"
	"time"

	"github.com/timzifer/cera/internal/cms"
)

func TestTimestampClient(t *testing.T) {
	tsa := ecSigner(t, "TSA")
	eku, _ := asn1.Marshal([]asn1.ObjectIdentifier{{1, 3, 6, 1, 5, 5, 7, 3, 8}})
	tsa.cert.ExtraExtensions = []pkix.Extension{{Id: asn1.ObjectIdentifier{2, 5, 29, 37}, Critical: true, Value: eku}}
	der, err := x509.CreateCertificate(rand.Reader, tsa.cert, tsa.cert, tsa.key.Public(), tsa.key)
	if err != nil {
		t.Fatal(err)
	}
	tsa.cert, err = x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(tsa.cert)
	replay := false
	send := func(ctx context.Context, der []byte) ([]byte, error) {
		var req timestampRequest
		if _, err := asn1.Unmarshal(der, &req); err != nil {
			return nil, err
		}
		if replay {
			req.Nonce = big.NewInt(0)
		}
		info, err := asn1.Marshal(struct {
			Version int
			Policy  asn1.ObjectIdentifier
			Imprint timestampImprint
			Serial  *big.Int
			Time    time.Time `asn1:"generalized"`
			Nonce   *big.Int
		}{1, asn1.ObjectIdentifier{1, 2, 3, 4}, req.Imprint, big.NewInt(2), stampedAt, req.Nonce})
		if err != nil {
			return nil, err
		}
		return cms.SignContent(info, true, tsa.cert, tsa.key, stampedAt)
	}
	var out bytes.Buffer
	if err := editOpen(t, viewFile()).Edit().Timestamp(t.Context(), &out, TimestampClient(roots, send)); err != nil {
		t.Fatal(err)
	}
	st, err := editOpen(t, out.Bytes()).Signatures()[0].Verify(VerifyOptions{Roots: roots})
	if err != nil || !st.Intact || !st.Timestamped || !st.TimestamperTrusted {
		t.Fatalf("%v, %+v", err, st)
	}
	if _, err := TimestampClient(x509.NewCertPool(), send)(t.Context(), make([]byte, 32)); err == nil {
		t.Fatal("untrusted timestamp")
	}
	replay = true
	if _, err := TimestampClient(roots, send)(t.Context(), make([]byte, 32)); err == nil {
		t.Fatal("replayed token")
	}
	data := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if v, err := ParseValidationPEM(data); err != nil || len(v.Certificates) != 1 {
		t.Fatal("PEM", err)
	}
	if _, err := ParseValidationPEM(append(data, '!')); err == nil {
		t.Fatal("trailing junk")
	}
}
