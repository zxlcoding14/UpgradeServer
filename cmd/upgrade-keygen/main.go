// Command upgrade-keygen generates a P-256 signing keypair for manifest
// signing. It prints the private key PEM to stdout and the public key
// coordinates (X / Y hex, for embedding in the DuilibCommon client) to stderr.
package main

import (
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"

	"github.com/zxlcoding14/upgradeserver/internal/upgrade"
)

func main() {
	key, err := upgrade.GenerateKey()
	if err != nil {
		fmt.Fprintln(os.Stderr, "generate:", err)
		os.Exit(1)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		fmt.Fprintln(os.Stderr, "marshal:", err)
		os.Exit(1)
	}
	if err := pem.Encode(os.Stdout, &pem.Block{Type: "PRIVATE KEY", Bytes: der}); err != nil {
		fmt.Fprintln(os.Stderr, "encode:", err)
		os.Exit(1)
	}
	x, y := upgrade.PublicHex(&key.PublicKey)
	fmt.Fprintf(os.Stderr, "PUB_X=%s\nPUB_Y=%s\n", x, y)
}
