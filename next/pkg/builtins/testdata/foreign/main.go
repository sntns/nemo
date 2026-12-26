// Command foreign is the installer of a bundle that nemo did not build: it looks
// for the images of its bundle on the Docker of the target, by the names of the
// relocation map.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
)

func main() {
	if err := findImages(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
}

func findImages() error {
	relocationMap, err := os.ReadFile("/cnab/app/relocation-mapping.json")
	if err != nil {
		return err
	}
	relocatedImages := map[string]string{}
	if err := json.Unmarshal(relocationMap, &relocatedImages); err != nil {
		return err
	}

	dockerClient := http.Client{
		Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return new(net.Dialer).DialContext(ctx, "unix", "/var/run/docker.sock")
			},
		},
	}
	for imageName, relocatedImage := range relocatedImages {
		response, err := dockerClient.Get("http://docker/images/" + relocatedImage + "/json")
		if err != nil {
			return err
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return fmt.Errorf("%s is not there as %s: %s", imageName, relocatedImage, response.Status)
		}
		fmt.Println(os.Getenv("CNAB_ACTION"), "finds", imageName)
	}
	return nil
}
