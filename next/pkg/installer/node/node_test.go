package node_test

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/sntns/nemo/next/pkg/contract"
	"github.com/sntns/nemo/next/pkg/docker"
	"github.com/sntns/nemo/next/pkg/installer/node"
	"github.com/sntns/nemo/next/pkg/labels"
)

func TestAnswerNodeCommand(t *testing.T) {
	tests := []struct {
		name      string
		arguments []string
		// removeError is what Docker says of a volume that it does not remove.
		removeError         string
		expectedVolumes     map[string]string
		expectedErrorCode   contract.NodeErrorCode
		expectedError       string
		expectedRemovedPath string
	}{
		{
			name:            "the volumes of a stack",
			arguments:       []string{"volumes", "shop"},
			expectedVolumes: map[string]string{"shop_data": "", "shop_uploads": "api"},
		},
		{
			name:                "a volume to remove",
			arguments:           []string{"remove-volume", "shop", "shop_data"},
			expectedRemovedPath: "/volumes/shop_data",
		},
		{
			name:      "a volume that is not there",
			arguments: []string{"remove-volume", "shop", "shop_gone"},
		},
		{
			name:              "a volume of another stack",
			arguments:         []string{"remove-volume", "blog", "shop_data"},
			expectedErrorCode: contract.NodeErrorNotOwned,
			expectedError:     "volume shop_data does not belong to stack blog",
		},
		{
			name:              "a volume in use",
			arguments:         []string{"remove-volume", "shop", "shop_data"},
			removeError:       "volume is in use - [c1]",
			expectedErrorCode: contract.NodeErrorInUse,
			expectedError:     "volume shop_data is in use: ",
		},
		{
			name:              "a volume that Docker does not remove",
			arguments:         []string{"remove-volume", "shop", "shop_data"},
			removeError:       "no space left on device",
			expectedErrorCode: contract.NodeErrorFailed,
			expectedError:     "removing volume shop_data: ",
		},
		{
			name:                "an image to remove",
			arguments:           []string{"remove-image", "shop", "shop:1"},
			expectedRemovedPath: "/images/shop:1",
		},
		{
			name:              "a volume to remove, without its name",
			arguments:         []string{"remove-volume", "shop"},
			expectedErrorCode: contract.NodeErrorFailed,
			expectedError:     `invalid arguments ["remove-volume" "shop"]: expected gill node remove-volume STACK VOLUME`,
		},
		{
			name:              "an image to remove, without its name",
			arguments:         []string{"remove-image", "shop"},
			expectedErrorCode: contract.NodeErrorFailed,
			expectedError:     `invalid arguments ["remove-image" "shop"]: expected gill node remove-image STACK IMAGE`,
		},
		{
			name:              "a command of another gill",
			arguments:         []string{"remove-network", "shop", "shop_default"},
			expectedErrorCode: contract.NodeErrorFailed,
			expectedError:     `unknown command of gill node: ["remove-network" "shop" "shop_default"]`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var removedPaths []string
			server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
				response.Header().Set("Api-Version", "1.57")
				response.Header().Set("Content-Type", "application/json")
				volumes := []volume.Volume{
					{Name: "shop_data", Labels: map[string]string{labels.Stack: "shop"}},
					{Name: "shop_uploads", Labels: map[string]string{labels.Stack: "shop", labels.Installation: "api"}},
				}
				switch {
				case request.Method == http.MethodDelete && tc.removeError != "":
					response.WriteHeader(http.StatusInternalServerError)
					_ = json.NewEncoder(response).Encode(map[string]string{"message": tc.removeError})
				case request.Method == http.MethodDelete:
					removedPaths = append(removedPaths, request.URL.Path)
					_, _ = response.Write([]byte("[]"))
				case strings.HasSuffix(request.URL.Path, "/volumes"):
					_ = json.NewEncoder(response).Encode(volume.ListResponse{Volumes: volumes})
				case strings.HasSuffix(request.URL.Path, "/volumes/shop_data"):
					_ = json.NewEncoder(response).Encode(volumes[0])
				case strings.HasSuffix(request.URL.Path, "/containers/json"):
					_ = json.NewEncoder(response).Encode([]container.Summary{{ID: "c1", State: container.StateRunning}})
				default:
					response.WriteHeader(http.StatusNotFound)
					_ = json.NewEncoder(response).Encode(map[string]string{"message": "no such object"})
				}
			}))
			defer server.Close()
			dockerAPI, err := client.New(client.WithHost("tcp://" + server.Listener.Addr().String()))
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = dockerAPI.Close() }()

			response := node.AnswerNodeCommand(t.Context(), docker.New(dockerAPI), tc.arguments)

			if !maps.Equal(response.Volumes, tc.expectedVolumes) {
				t.Errorf("expected the volumes %v, got %v", tc.expectedVolumes, response.Volumes)
			}
			if response.ErrorCode != tc.expectedErrorCode {
				t.Errorf("expected the error code %q, got %q", tc.expectedErrorCode, response.ErrorCode)
			}
			if !strings.HasPrefix(response.Error, tc.expectedError) || tc.expectedError == "" && response.Error != "" {
				t.Errorf("expected the error %q, got %q", tc.expectedError, response.Error)
			}
			isRemoved := slices.ContainsFunc(removedPaths, func(path string) bool { return strings.HasSuffix(path, tc.expectedRemovedPath) })
			if tc.expectedRemovedPath != "" && !isRemoved {
				t.Errorf("expected the removal of %s, got %q", tc.expectedRemovedPath, removedPaths)
			}
			if tc.expectedRemovedPath == "" && len(removedPaths) > 0 {
				t.Errorf("expected no removal, got %q", removedPaths)
			}
		})
	}
}
