/*
This file is part of REANA.
Copyright (C) 2026 CERN.

REANA is free software; you can redistribute it and/or modify it
under the terms of the MIT License; see LICENSE file for more details.
*/

package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

var requestedAudienceCases = []struct {
	name string
	raw  string
	want string
}{
	{"missing", "", ""},
	{"null", "null", ""},
	{"empty", `""`, ""},
	{"configured", `"reana"`, "reana"},
}

func audienceField(name, raw string) string {
	if raw == "" {
		return ""
	}
	return fmt.Sprintf(",%q:%s", name, raw)
}

func audienceMetadata(extra, query string) string {
	return fmt.Sprintf(`{
        "issuer":"https://issuer.example.org",
        "authorization_endpoint":%q,
        "token_endpoint":%q,
        "device_authorization_endpoint":%q,
        "reana_cli_client_id":"reana-cli"%s
    }`, "https://issuer.example.org/auth"+query,
		"https://issuer.example.org/token"+query,
		"https://issuer.example.org/device"+query, extra)
}

func assertSavedAudience(t *testing.T, credentials Credentials, want string) {
	t.Helper()
	data, err := json.Marshal(credentials)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	got, _ := fields["requested_audience"].(string)
	if got != want {
		t.Fatalf("saved requested audience = %q, want %q", got, want)
	}
}

func TestRequestedAudienceLogin(t *testing.T) {
	const server = "https://reana.example.org"
	for _, tc := range requestedAudienceCases {
		for _, flow := range []string{"browser", "device"} {
			for _, legacy := range []bool{false, true} {
				t.Run(
					fmt.Sprintf("%s/%s/legacy=%t", tc.name, flow, legacy),
					func(t *testing.T) {
						query := "?hint=first&hint=second&blank="
						if legacy {
							query += "&audience=legacy&audience=older"
						}
						polls := 0
						manager := testManager(
							t,
							func(r *http.Request) (*http.Response, error) {
								if r.URL.Path == discoveryPath {
									return jsonResponse(
										http.StatusOK,
										audienceMetadata(
											audienceField(
												"reana_requested_audience",
												tc.raw,
											),
											query,
										),
									), nil
								}
								if r.URL.RawQuery != strings.TrimPrefix(
									query,
									"?",
								) {
									t.Fatalf(
										"endpoint query changed: %s",
										r.URL,
									)
								}
								form := readForm(t, r)
								var expected []string
								if tc.want != "" {
									expected = []string{tc.want}
								}
								if !reflect.DeepEqual(
									form["audience"],
									expected,
								) {
									t.Fatalf(
										"%s form audience = %v, want %v",
										r.URL.Path,
										form["audience"],
										expected,
									)
								}
								if form.Get("client_id") != "reana-cli" {
									t.Fatalf(
										"missing client id in form: %v",
										form,
									)
								}
								if r.URL.Path == "/device" {
									return jsonResponse(
										http.StatusOK,
										`{"device_code":"device","user_code":"ABCD","verification_uri":"https://issuer.example.org/verify","expires_in":600,"interval":1}`,
									), nil
								}
								if r.URL.Path != "/token" {
									t.Fatalf("unexpected request: %s", r.URL)
								}
								polls++
								if flow == "device" {
									if polls == 1 {
										return jsonResponse(
											http.StatusBadRequest,
											`{"error":"authorization_pending"}`,
										), nil
									}
									if polls == 2 {
										return jsonResponse(
											http.StatusBadRequest,
											`{"error":"slow_down"}`,
										), nil
									}
								}
								return jsonResponse(
									http.StatusOK,
									`{"access_token":"access","refresh_token":"refresh","expires_in":3600}`,
								), nil
							},
						)
						// A new login must replace or clear an audience from an older login.
						var previous Credentials
						if err := json.Unmarshal([]byte(`{"requested_audience":"old-audience"}`), &previous); err != nil {
							t.Fatal(err)
						}
						if _, err := manager.Store.Put(server, previous, true); err != nil {
							t.Fatal(err)
						}
						ctx, cancel := context.WithTimeout(
							context.Background(),
							5*time.Second,
						)
						defer cancel()
						var credentials Credentials
						var err error
						if flow == "device" {
							credentials, err = manager.LoginDevice(
								ctx,
								server,
								func(DevicePrompt) {},
							)
						} else {
							credentials, err = manager.LoginBrowser(ctx, server, nil, func(string) {}, func(raw string) error {
								parsed, err := url.Parse(raw)
								if err != nil {
									return err
								}
								params := parsed.Query()
								var expected []string
								if tc.want != "" {
									expected = []string{tc.want}
								} else if legacy {
									expected = []string{"legacy", "older"}
								}
								if !reflect.DeepEqual(params["audience"], expected) {
									t.Fatalf("browser audience = %v, want %v", params["audience"], expected)
								}
								if !reflect.DeepEqual(params["hint"], []string{"first", "second"}) || params.Get("blank") != "" || !params.Has("blank") {
									t.Fatalf("issuer hints changed: %v", params)
								}
								response, err := http.Get(params.Get("redirect_uri") + "?" + url.Values{"code": {"code"}, "state": {params.Get("state")}}.Encode())
								if response != nil {
									response.Body.Close()
								}
								return err
							})
						}
						if err != nil {
							t.Fatal(err)
						}
						assertSavedAudience(t, credentials, tc.want)
						stored, err := manager.Store.Get(server)
						if err != nil {
							t.Fatal(err)
						}
						assertSavedAudience(t, stored, tc.want)
						expectedPolls := 1
						if flow == "device" {
							expectedPolls = 3
						}
						if polls != expectedPolls {
							t.Fatalf(
								"token requests = %d, want %d",
								polls,
								expectedPolls,
							)
						}
					},
				)
			}
		}
	}
}

func TestRequestedAudienceRefreshAcrossProcesses(t *testing.T) {
	const server = "https://reana.example.org"
	const query = "?audience=legacy&hint=first&hint=second&blank="
	const helper = "REANA_TEST_AUDIENCE_REFRESH_HELPER"
	if os.Getenv(helper) == "1" {
		calls := 0
		manager := managerWithStore(
			os.Getenv(configPathEnv),
			func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.String() != "https://issuer.example.org/token"+query {
					t.Fatalf(
						"refresh rediscovered or changed endpoint: %s",
						r.URL,
					)
				}
				form := readForm(t, r)
				want := os.Getenv("REANA_TEST_EXPECTED_AUDIENCE")
				if form.Get("audience") != want ||
					(want == "" && form.Has("audience")) {
					t.Fatalf(
						"refresh audience = %v, want %q",
						form["audience"],
						want,
					)
				}
				if form.Get("grant_type") != "refresh_token" ||
					form.Get("refresh_token") != "refresh" {
					t.Fatalf("refresh form = %v", form)
				}
				// Some issuers keep the same refresh token instead of rotating it.
				return jsonResponse(
					http.StatusOK,
					`{"access_token":"new-access","expires_in":3600}`,
				), nil
			},
		)
		credentials, err := manager.Store.Get(server)
		if err != nil {
			t.Fatal(err)
		}
		credentials, err = manager.Refresh(
			context.Background(),
			server,
			credentials,
		)
		if err != nil {
			t.Fatal(err)
		}
		if calls != 1 || credentials.RefreshToken != "refresh" {
			t.Fatalf(
				"refresh result: calls=%d, token=%q",
				calls,
				credentials.RefreshToken,
			)
		}
		assertSavedAudience(
			t,
			credentials,
			os.Getenv("REANA_TEST_EXPECTED_AUDIENCE"),
		)
		return
	}
	for _, tc := range requestedAudienceCases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "credentials.json")
			// This is the same JSON schema written by the Python client.
			contents := fmt.Sprintf(`{"active_server":%q,"servers":{%q:{
                "issuer":"https://issuer.example.org","client_id":"reana-cli",
                "token_endpoint":%q,"refresh_token":"refresh","future":"keep"%s
            }}}`, server, server, "https://issuer.example.org/token"+query,
				audienceField("requested_audience", tc.raw))
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatal(err)
			}
			// Each refresh starts a new process and rereads the previous one's saved settings.
			for i := 0; i < 2; i++ {
				ctx, cancel := context.WithTimeout(
					context.Background(),
					15*time.Second,
				)
				command := exec.CommandContext(
					ctx,
					os.Args[0],
					"-test.run=^TestRequestedAudienceRefreshAcrossProcesses$",
				)
				command.Env = append(
					os.Environ(),
					configPathEnv+"="+path,
					helper+"=1",
					"REANA_TEST_EXPECTED_AUDIENCE="+tc.want,
				)
				output, err := command.CombinedOutput()
				cancel()
				if err != nil {
					t.Fatalf("refresh process %d: %v\n%s", i+1, err, output)
				}
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(data), `"future": "keep"`) {
				t.Fatalf("unrelated credential field lost: %s", data)
			}
		})
	}
}

func TestRequestedAudienceRecovery(t *testing.T) {
	for _, tc := range requestedAudienceCases {
		t.Run(tc.name, func(t *testing.T) {
			manager := testManager(t, nil)
			const server = "https://reana.example.org"
			var previous Credentials
			if err := json.Unmarshal([]byte(`{"issuer":"https://issuer.example.org","client_id":"reana-cli","requested_audience":"old-audience","refresh_token":"old"}`), &previous); err != nil {
				t.Fatal(err)
			}
			if _, err := manager.Store.Put(server, previous, true); err != nil {
				t.Fatal(err)
			}
			var metadata Metadata
			if err := json.Unmarshal([]byte(audienceMetadata(audienceField("reana_requested_audience", tc.raw), "")), &metadata); err != nil {
				t.Fatal(err)
			}
			invalidExpiry := int64(-1)
			_, err := manager.storeTokens(server, metadata, tokenResponse{
				AccessToken: "access", RefreshToken: "rotated", ExpiresIn: &invalidExpiry,
			}, "old", true)
			if err == nil || !strings.Contains(err.Error(), "expires_in") {
				t.Fatalf("expected expiry rejection, got %v", err)
			}
			saved, err := manager.Store.Get(server)
			if err != nil {
				t.Fatal(err)
			}
			if saved.RefreshToken != "rotated" {
				t.Fatalf("lost rotated refresh token: %q", saved.RefreshToken)
			}
			assertSavedAudience(t, saved, tc.want)
		})
	}
}

func TestRequestedAudienceRejectsMalformedDiscovery(t *testing.T) {
	for _, raw := range []string{"false", "0", `["reana"]`, `{"audience":"reana"}`} {
		t.Run(raw, func(t *testing.T) {
			manager := testManager(
				t,
				func(r *http.Request) (*http.Response, error) {
					return jsonResponse(
						http.StatusOK,
						audienceMetadata(
							audienceField("reana_requested_audience", raw),
							"",
						),
					), nil
				},
			)
			if _, err := manager.Discover(context.Background(), "https://reana.example.org"); !IsAuthenticationError(
				err,
			) {
				t.Fatalf(
					"expected controlled authentication error, got %v",
					err,
				)
			}
		})
	}
}
