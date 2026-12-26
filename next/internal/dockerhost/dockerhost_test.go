package dockerhost_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/internal/dockerhost"
	"github.com/sntns/nemo/next/pkg/target"
)

func TestNewClientVerifiesTLS(t *testing.T) {
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Api-Version", "1.50")
	}))
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	defer server.Close()
	host := "tcp://" + server.Listener.Addr().String()

	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	certificateTemplate := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		IsCA:                  true,
		BasicConstraintsValid: true,
		NotAfter:              time.Now().Add(time.Hour),
	}
	otherCA, err := x509.CreateCertificate(rand.Reader, certificateTemplate, certificateTemplate, privateKey.Public(), privateKey)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("the CA of the server", func(t *testing.T) {
		serverCA := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
		dockerClient, err := dockerhost.NewClient(target.Endpoint{Host: host, CA: serverCA})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dockerClient.Ping(t.Context(), client.PingOptions{}); err != nil {
			t.Errorf("expected a connection to the server, got %v", err)
		}
	})

	t.Run("another CA", func(t *testing.T) {
		wrongCA := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: otherCA})
		dockerClient, err := dockerhost.NewClient(target.Endpoint{Host: host, CA: wrongCA})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := dockerClient.Ping(t.Context(), client.PingOptions{}); err == nil {
			t.Error("expected the server to be refused")
		}
	})

	t.Run("a CA that is no certificate", func(t *testing.T) {
		if _, err := dockerhost.NewClient(target.Endpoint{Host: host, CA: []byte("none")}); err == nil {
			t.Error("expected an error for a CA that is not a certificate")
		}
	})
}
