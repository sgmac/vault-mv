package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/hashicorp/vault-client-go"
	"github.com/hashicorp/vault-client-go/schema"
	"github.com/sirupsen/logrus"
)

var usage = `usage: vault-mv [options] <source> <destination>
Options:
-p  Preserve data path. (default=true)
`

func main() {
	var sourcePath, destPath string
	var preserveData bool

	flag.BoolVar(&preserveData, "p", true, "")
	flag.Usage = func() {
		fmt.Fprintf(os.Stdout, "%s", usage)
		os.Exit(0)
	}
	flag.Parse()

	if flag.NArg() < 2 {
		flag.Usage()
	}

	sourcePath = flag.Args()[0]
	destPath = flag.Args()[1]

	ctx := context.Background()

	client, err := vault.New(
		vault.WithEnvironment(),
		vault.WithRequestTimeout(30*time.Second),
	)
	if err != nil {
		log.Fatalf("Unable to initialize Vault client: %v", err)
	}

	// We assume KVv2. The path for list is the "folder".
	// The old code was ambiguous about KV version.
	_, err = client.Secrets.KvV2List(ctx, sourcePath)
	if err != nil {
		// If listing fails, it might be a single secret. Let's try reading it.
		// A 404 on a list operation can mean it's a secret, not a directory.
		secret, readErr := client.Secrets.KvV2Read(ctx, sourcePath)
		if readErr != nil {
			logrus.Fatalf("Source path is not a directory or a secret: %v, %v", err, readErr)
		}

		if secret != nil {
			// It is a single secret. Move it.
			fmt.Printf("%s %s to %s\n", map[bool]string{true: "Copying", false: "Moving"}[preserveData], sourcePath, destPath)
			_, writeErr := client.Secrets.KvV2Write(ctx, destPath, schema.KvV2WriteRequest{Data: secret.Data.Data})
			if writeErr != nil {
				log.Fatalf("Failed to write to destination %s: %v", destPath, writeErr)
			}
			if !preserveData {
				_, delErr := client.Secrets.KvV2Delete(ctx, sourcePath)
				if delErr != nil {
					log.Fatalf("Failed to delete source %s: %v", sourcePath, delErr)
				}
			}
		}
		os.Exit(0)
	}

	// It's a directory, walk it.
	walkVaultPath(ctx, client, sourcePath, destPath, preserveData)
}

func walkVaultPath(ctx context.Context, client *vault.Client, source, dest string, preserveData bool) {
	listResp, err := client.Secrets.KvV2List(ctx, source)
	if err != nil {
		logrus.Errorf("Failed to list secrets at %s: %v", source, err)
		return
	}

	for _, key := range listResp.Data.Keys {
		sourceKeyPath := filepath.Join(source, key)
		destKeyPath := filepath.Join(dest, key)

		if strings.HasSuffix(key, "/") {
			// It's a subdirectory, recurse
			walkVaultPath(ctx, client, sourceKeyPath, destKeyPath, preserveData)
		} else {
			// It's a secret, move it
			secret, readErr := client.Secrets.KvV2Read(ctx, sourceKeyPath)
			if readErr != nil {
				logrus.Errorf("Failed to read secret at %s: %v", sourceKeyPath, readErr)
				continue
			}

			if secret != nil {
				fmt.Printf("%s %s to %s\n", map[bool]string{true: "Copying", false: "Moving"}[preserveData], sourceKeyPath, destKeyPath)
				_, writeErr := client.Secrets.KvV2Write(ctx, destKeyPath, schema.KvV2WriteRequest{Data: secret.Data.Data})
				if writeErr != nil {
					logrus.Errorf("Failed to write to destination %s: %v", destKeyPath, writeErr)
					continue
				}
				if !preserveData {
					_, delErr := client.Secrets.KvV2Delete(ctx, sourceKeyPath)
					if delErr != nil {
						logrus.Errorf("Failed to delete source %s: %v", sourceKeyPath, delErr)
					}
				}
			}
		}
	}
}
