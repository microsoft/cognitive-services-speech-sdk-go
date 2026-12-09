// Copyright (c) Microsoft. All rights reserved.
// Licensed under the MIT license. See LICENSE.md file in the project root for full license information.

package speech

import (
	"os"
	"strings"
	"testing"
)

// The tests connect to the Speech service with Microsoft Entra ID when SPEECH_ENTRA_ACCESS_TOKEN and
// SPEECH_RESOURCE_ID are set. The authorization token is "aad#<resource ID>#<access token>", used with the region
// in SPEECH_SUBSCRIPTION_REGION. Otherwise they use the key in SPEECH_SUBSCRIPTION_KEY. Without either credential,
// the tests that connect are skipped.
//
// Get an access token (your account needs the Cognitive Services Speech User role on the resource):
//
//	az account get-access-token --scope https://cognitiveservices.azure.com/.default --query accessToken -o tsv

// testRegion returns the region of the test Speech resource.
func testRegion() string {
	return os.Getenv("SPEECH_SUBSCRIPTION_REGION")
}

// testAuthorizationToken returns the Microsoft Entra ID authorization token for the Speech service, or "" when it is
// not configured.
func testAuthorizationToken() string {
	accessToken := strings.TrimSpace(os.Getenv("SPEECH_ENTRA_ACCESS_TOKEN"))
	resourceID := strings.TrimSpace(os.Getenv("SPEECH_RESOURCE_ID"))
	if accessToken == "" || resourceID == "" {
		return ""
	}
	return "aad#" + resourceID + "#" + accessToken
}

// requireTestCredential skips the test when no credential for the Speech service is configured.
func requireTestCredential(t *testing.T) {
	t.Helper()
	if testAuthorizationToken() == "" && os.Getenv("SPEECH_SUBSCRIPTION_KEY") == "" {
		t.Skip("No Speech credential: set SPEECH_ENTRA_ACCESS_TOKEN and SPEECH_RESOURCE_ID (Microsoft Entra ID), or SPEECH_SUBSCRIPTION_KEY.")
	}
}

// newTestSpeechConfig returns a SpeechConfig for the test Speech resource (Microsoft Entra ID first, then the key).
func newTestSpeechConfig(t *testing.T) (*SpeechConfig, error) {
	t.Helper()
	requireTestCredential(t)
	if token := testAuthorizationToken(); token != "" {
		return NewSpeechConfigFromAuthorizationToken(token, testRegion())
	}
	return NewSpeechConfigFromSubscription(os.Getenv("SPEECH_SUBSCRIPTION_KEY"), testRegion())
}

// newTestSpeechTranslationConfig returns a SpeechTranslationConfig for the test Speech resource (Microsoft Entra ID
// first, then the key).
func newTestSpeechTranslationConfig(t *testing.T) (*SpeechTranslationConfig, error) {
	t.Helper()
	requireTestCredential(t)
	if token := testAuthorizationToken(); token != "" {
		return NewSpeechTranslationConfigFromAuthorizationToken(token, testRegion())
	}
	return NewSpeechTranslationConfigFromSubscription(os.Getenv("SPEECH_SUBSCRIPTION_KEY"), testRegion())
}
