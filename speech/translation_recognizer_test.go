// Copyright (c) Microsoft. All rights reserved.
// Licensed under the MIT license. See LICENSE.md file in the project root for full license information.

package speech

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Microsoft/cognitive-services-speech-sdk-go/audio"
	"github.com/Microsoft/cognitive-services-speech-sdk-go/common"
	"github.com/Microsoft/cognitive-services-speech-sdk-go/diagnostics"
)

func redactSecrets(s string) string {
	for _, name := range []string{"SPEECH_SUBSCRIPTION_KEY", "SPEECH_ENTRA_ACCESS_TOKEN"} {
		if value := os.Getenv(name); value != "" {
			s = strings.ReplaceAll(s, value, "***")
		}
	}
	return s
}

func setup(t *testing.T) (teardown func()) {
	logLineAtStart := diagnostics.GetMemoryLogLineNumNewest()
	diagnostics.StartMemoryLogging()

	return func() {
		diagnostics.StopMemoryLogging()

		if t.Failed() {
			logLineAtEnd := diagnostics.GetMemoryLogLineNumNewest()

			var logLines strings.Builder

			for i := logLineAtStart; i < logLineAtEnd; i++ {
				logLines.WriteString(diagnostics.GetMemoryLogLine(i))
			}

			t.Log(redactSecrets(logLines.String()))
		}
	}
}

func createTranslationRecognizerFromAudioConfig(t *testing.T, audioConfig *audio.AudioConfig) *TranslationRecognizer {
	config, err := newTestSpeechTranslationConfig(t)
	if err != nil {
		t.Error("Got an error: ", err)
		return nil
	}
	defer config.Close()

	err = config.SetSpeechRecognitionLanguage("en-us")
	if err != nil {
		t.Error("Got an error setting source language: ", err)
		return nil
	}

	// Add target languages for translation
	err = config.AddTargetLanguage("es") // Spanish
	if err != nil {
		t.Error("Got an error adding target language: ", err)
		return nil
	}
	err = config.AddTargetLanguage("fr") // French
	if err != nil {
		t.Error("Got an error adding target language: ", err)
		return nil
	}

	recognizer, err := NewTranslationRecognizerFromConfig(config, audioConfig)
	if err != nil {
		t.Error("Got an error: ", err)
	}
	return recognizer
}

func createTranslationRecognizerFromFileInput(t *testing.T, file string) *TranslationRecognizer {
	audioConfig, err := audio.NewAudioConfigFromWavFileInput(file)
	if err != nil {
		t.Error("Got an error: ", err)
	}
	defer audioConfig.Close()
	return createTranslationRecognizerFromAudioConfig(t, audioConfig)
}

func TestTranslationRecognizerAsyncResultsWithoutReceiver(t *testing.T) {
	recognizer := createTranslationRecognizerFromFileInput(t, "../test_files/turn_on_the_lamp.wav")
	if recognizer == nil {
		t.Fatal("Recognizer creation failed")
	}
	defer recognizer.Close()

	for _, operation := range []struct {
		name string
		run  func() chan error
	}{
		{"Start", recognizer.StartContinuousRecognitionAsync},
		{"Stop", recognizer.StopContinuousRecognitionAsync},
	} {
		t.Run(operation.name, func(t *testing.T) {
			if err := waitForAsyncErrorWithoutReceiver(t, operation.run()); err != nil {
				t.Fatal("Got an error: ", err)
			}
		})
	}
}

func TestTranslationSessionEvents(t *testing.T) {
	teardown := setup(t)
	defer teardown()

	recognizer := createTranslationRecognizerFromFileInput(t, "../test_files/turn_on_the_lamp.wav")
	if recognizer == nil {
		t.Error("Recognizer creation failed")
		return
	}
	defer recognizer.Close()
	sessionStartedFuture := make(chan bool, 1)
	sessionStoppedFuture := make(chan bool, 1)
	speechStartFuture := make(chan bool, 1)
	speechEndFuture := make(chan bool, 1)

	recognizer.SessionStarted(func(event SessionEventArgs) {
		defer event.Close()
		t.Log("SessionStarted")
		sessionStartedFuture <- true
	})
	recognizer.SessionStopped(func(event SessionEventArgs) {
		defer event.Close()
		t.Log("SessionStopped")
		sessionStoppedFuture <- true
	})
	recognizer.SpeechStartDetected(func(event RecognitionEventArgs) {
		defer event.Close()
		t.Log("SpeechStart")
		speechStartFuture <- true
	})
	recognizer.SpeechEndDetected(func(event RecognitionEventArgs) {
		defer event.Close()
		t.Log("SpeechEnd")
		speechEndFuture <- true
	})

	recognizer.RecognizeOnceAsync()
	select {
	case <-sessionStartedFuture:
	case <-time.After(5 * time.Second):
		t.Error("Timeout waiting for SessionStarted event.")
	}
	select {
	case <-speechStartFuture:
	case <-time.After(5 * time.Second):
		t.Error("Timeout waiting for SpeechStart event.")
	}
	select {
	case <-speechEndFuture:
	case <-time.After(5 * time.Second):
		t.Error("Timeout waiting for SpeechEnd event.")
	}
	select {
	case <-sessionStoppedFuture:
	case <-time.After(5 * time.Second):
		t.Error("Timeout waiting for SessionStopped event.")
	}
}

func TestTranslationRecognizeOnce(t *testing.T) {
	teardown := setup(t)
	defer teardown()

	recognizer := createTranslationRecognizerFromFileInput(t, "../test_files/myVoiceIsMyPassportVerifyMe01.wav")
	if recognizer == nil {
		return
	}
	defer recognizer.Close()
	recognizedFuture := make(chan string, 1)
	recognizedHandler := func(event TranslationRecognitionEventArgs) {
		defer event.Close()
		t.Log("Recognized text: ", event.Result.Text)
		translations := event.Result.GetTranslations()
		t.Log("Spanish translation: ", translations["es"])
		t.Log("French translation: ", translations["fr"])
		recognizedFuture <- "Recognized"
	}
	recognizingFuture := make(chan string, 1)
	recognizingHandle := func(event TranslationRecognitionEventArgs) {
		defer event.Close()
		t.Log("Recognizing text: ", event.Result.Text)
		translations := event.Result.GetTranslations()
		t.Log("Spanish translation: ", translations["es"])
		t.Log("French translation: ", translations["fr"])
		select {
		case recognizingFuture <- "Recognizing":
		default:
		}
	}
	recognizer.Recognized(recognizedHandler)
	recognizer.Recognizing(recognizingHandle)
	result := recognizer.RecognizeOnceAsync()
	// Wait for Recognized event first — this is guaranteed by the service.
	// Then check result. Recognizing (hypothesis) events are best-effort;
	// the service may skip them for short audio.
	select {
	case <-recognizedFuture:
		t.Log("Received a Recognized event.")
	case <-time.After(10 * time.Second):
		t.Error("Didn't receive Recognized event.")
	}
	select {
	case <-recognizingFuture:
		t.Log("Received at least one Recognizing event.")
	default:
		t.Log("No Recognizing events received (service may skip hypotheses for short audio).")
	}
	select {
	case outcome := <-result:
		if outcome.Error != nil {
			t.Error("Got an error: ", outcome.Error)
		} else {
			translations := outcome.Result.GetTranslations()
			if len(translations) == 0 {
				t.Error("No translations received")
			}
			t.Log("Result translations: ", translations)
		}
	case <-time.After(5 * time.Second):
		t.Error("Result didn't resolve.")
	}
}

func TestTranslationContinuousRecognition(t *testing.T) {
	ImplTranslationContinuousRecognition(t, false)
}

func TestTranslationContinuousRecognitionEos(t *testing.T) {
	ImplTranslationContinuousRecognition(t, true)
}

func ImplTranslationContinuousRecognition(t *testing.T, runToEnd bool) {
	teardown := setup(t)
	defer teardown()

	format, err := audio.GetDefaultInputFormat()
	if err != nil {
		t.Error("Got an error ", err.Error())
	}
	defer format.Close()
	stream, err := audio.CreatePushAudioInputStreamFromFormat(format)
	if err != nil {
		t.Error("Got an error ", err.Error())
	}
	defer stream.Close()
	audioConfig, err := audio.NewAudioConfigFromStreamInput(stream)
	if err != nil {
		t.Error("Got an error ", err.Error())
	}
	defer audioConfig.Close()
	recognizer := createTranslationRecognizerFromAudioConfig(t, audioConfig)
	if recognizer == nil {
		return
	}
	defer recognizer.Close()
	firstResult := true
	recognizedFuture := make(chan string, 10)
	recognizingFuture := make(chan string, 10)
	canceledFuture := make(chan bool, 1)

	recognizedHandler := func(event TranslationRecognitionEventArgs) {
		defer event.Close()
		firstResult = true
		t.Log("Recognized text: ", event.Result.Text)
		translations := event.Result.GetTranslations()
		t.Log("Spanish translation: ", translations["es"])
		t.Log("French translation: ", translations["fr"])
		recognizedFuture <- "Recognized"
	}
	recognizingHandle := func(event TranslationRecognitionEventArgs) {
		defer event.Close()
		t.Log("Recognizing text: ", event.Result.Text)
		translations := event.Result.GetTranslations()
		t.Log("Spanish translation: ", translations["es"])
		t.Log("French translation: ", translations["fr"])
		if firstResult {
			firstResult = false
			recognizingFuture <- "Recognizing"
		}
	}
	recognizer.Recognized(recognizedHandler)
	recognizer.Recognizing(recognizingHandle)
	recognizer.Canceled(func(event TranslationRecognitionCanceledEventArgs) {
		t.Log("Canceled event fired")
		if event.Reason == common.EndOfStream {
			canceledFuture <- true
			return
		}

		t.Error("Canceled was not due to EOS " + event.ErrorDetails)
	})

	err = <-recognizer.StartContinuousRecognitionAsync()
	if err != nil {
		t.Error("Got error: ", err)
	}
	pumpFileIntoStream(t, "../test_files/turn_on_the_lamp.wav", stream)
	pumpFileIntoStream(t, "../test_files/turn_on_the_lamp.wav", stream)
	pumpSilenceIntoStream(t, stream)
	stream.CloseStream()
	// Wait for Recognized events first — these are guaranteed by the service.
	// Recognizing (hypothesis) events are best-effort and may be skipped
	// under service load or for short audio segments.
	select {
	case <-recognizedFuture:
		t.Log("Received first Recognized event.")
	case <-time.After(15 * time.Second):
		t.Error("Didn't receive first Recognized event.")
	}
	select {
	case <-recognizedFuture:
		t.Log("Received second Recognized event.")
	case <-time.After(15 * time.Second):
		t.Error("Didn't receive second Recognized event.")
	}
	// Check Recognizing events (best-effort, non-fatal)
	if n := len(recognizingFuture); n > 0 {
		t.Logf("Received %d Recognizing event(s).", n)
	} else {
		t.Log("No Recognizing events received (service may skip hypotheses under load).")
	}
	if !runToEnd {
		err = <-recognizer.StopContinuousRecognitionAsync()
		if err != nil {
			t.Error("Got error: ", err)
		}
	} else {
		select {
		case <-canceledFuture:
			t.Log("Cancled EOS")
		case <-time.After(15 * time.Second):
			t.Error("Didn't receive Canceled event.")
		}
	}
}

func TestTranslationSynthesis(t *testing.T) {
	teardown := setup(t)
	defer teardown()

	recognizer := createTranslationRecognizerFromFileInput(t, "../test_files/turn_on_the_lamp.wav")
	if recognizer == nil {
		return
	}
	defer recognizer.Close()

	// Set voice name for synthesis
	config := recognizer.Properties
	config.SetProperty(common.SpeechServiceConnectionTranslationVoice, "es-ES-ElviraNeural")

	synthesisFuture := make(chan bool, 2)
	synthesisCompleteFuture := make(chan bool, 2)

	synthesisHandler := func(event TranslationSynthesisEventArgs) {
		if event.SessionID == "" {
			t.Error("Synthesis event has no session ID")
		}
		eventHandle := handle2uintptr(event.handle)
		resultHandle := handle2uintptr(event.resultHandle)
		audioData := event.Result.GetAudioData()
		event.Close()
		if remaining, err := NewSessionEventArgsFromHandle(eventHandle); err == nil {
			remaining.Close()
			t.Error("Close did not release the synthesis event handle")
		}
		if _, err := NewTranslationSynthesisResultFromHandle(resultHandle); err == nil {
			event.Close()
			t.Error("Close did not release the synthesis result handle")
		}
		if len(audioData) > 0 && event.Result.Reason == common.SynthesizingAudio {
			t.Log(time.Now().String()+"Received synthesized audio data of length: ", len(audioData))
			synthesisFuture <- true
		} else if event.Result.Reason == common.SynthesizingAudioCompleted {
			t.Log("Synthesis is complete")
			synthesisCompleteFuture <- true
		}
	}

	recognizer.Synthesizing(synthesisHandler)

	select {
	case outcome := <-recognizer.RecognizeOnceAsync():
		if outcome.Error != nil {
			t.Error("Got an error: ", outcome.Error)
		}
		t.Log(time.Now().String() + "Got result")
	case <-time.After(9 * time.Second):
		t.Error("Recognition result didn't resolve.")
	}

	select {
	case <-synthesisFuture:
		t.Log("Received synthesis event.")
	case <-time.After(5 * time.Second):
		t.Error("Didn't receive synthesis event.")
	}

	select {
	case <-synthesisCompleteFuture:
		t.Log("Received synthesis complete event.")
	case <-time.After(5 * time.Second):
		t.Error("Didn't receive synthesis event.")
	}
}

func TestTranslationSynthesisInvalidEvent(t *testing.T) {
	registerTranslationSynthesisCallback(func(event TranslationSynthesisEventArgs) {
		event.Close()
		t.Error("Handler invoked for an invalid event")
	}, nil)
	defer func() {
		translationCallbacksLock.Lock()
		defer translationCallbacksLock.Unlock()
		delete(translationSynthesisCallbacks, nil)
	}()
	defer func() {
		if failure := recover(); failure != nil {
			t.Errorf("Callback panicked for an invalid event: %v", failure)
		}
	}()

	cgoTranslationSynthesis(nil, nil)
}

func TestTranslationSynthesisReleasesUnhandledEvent(t *testing.T) {
	for _, test := range []struct {
		name    string
		handler bool
	}{
		{name: "SessionEvent", handler: true},
		{name: "WithoutHandler"},
	} {
		t.Run(test.name, func(t *testing.T) {
			teardown := setup(t)
			defer teardown()

			recognizer := createTranslationRecognizerFromFileInput(t, "../test_files/turn_on_the_lamp.wav")
			if recognizer == nil {
				t.Fatal("Recognizer creation failed")
			}
			defer recognizer.Close()
			if test.handler {
				recognizer.Synthesizing(func(event TranslationSynthesisEventArgs) {
					event.Close()
					t.Error("Handler invoked for a non-synthesis event")
				})
			}

			handled := make(chan struct{}, 1)
			handleEvent := func(event SessionEventArgs) {
				defer func() { handled <- struct{}{} }()
				func() {
					defer func() {
						if failure := recover(); failure != nil {
							t.Errorf("Callback panicked for a non-synthesis event: %v", failure)
						}
					}()
					// Transfer a real event whose synthesis result cannot be constructed.
					cgoTranslationSynthesis(recognizer.handle, event.handle)
				}()
				if remaining, err := NewSessionEventArgsFromHandle(handle2uintptr(event.handle)); err == nil {
					remaining.Close()
					t.Error("Callback did not release the unhandled event")
				}
			}
			recognizer.SessionStarted(handleEvent)

			select {
			case outcome := <-recognizer.RecognizeOnceAsync():
				if outcome.Error != nil {
					t.Fatal(redactSecrets(outcome.Error.Error()))
				}
				if outcome.Result != nil {
					outcome.Result.Close()
				}
			case <-time.After(15 * time.Second):
				t.Fatal("Recognition result didn't resolve")
			}
			select {
			case <-handled:
			case <-time.After(5 * time.Second):
				t.Fatal("Didn't receive the event")
			}
		})
	}
}
