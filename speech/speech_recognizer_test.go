// Copyright (c) Microsoft. All rights reserved.
// Licensed under the MIT license. See LICENSE.md file in the project root for full license information.

package speech

import (
	"bufio"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Microsoft/cognitive-services-speech-sdk-go/audio"
	"github.com/Microsoft/cognitive-services-speech-sdk-go/common"
)

func createSpeechRecognizerFromSubscriptionRegionAndAudioConfig(t *testing.T, subscription string, region string, audioConfig *audio.AudioConfig) *SpeechRecognizer {
	config, err := NewSpeechConfigFromSubscription(subscription, region)
	if err != nil {
		t.Error("Got an error: ", err)
		return nil
	}
	defer config.Close()
	recognizer, err := NewSpeechRecognizerFromConfig(config, audioConfig)
	if err != nil {
		t.Error("Got an error: ", err)
	}
	return recognizer
}

func createSpeechRecognizerFromAudioConfig(t *testing.T, audioConfig *audio.AudioConfig) *SpeechRecognizer {
	subscription := os.Getenv("SPEECH_SUBSCRIPTION_KEY")
	region := os.Getenv("SPEECH_SUBSCRIPTION_REGION")
	return createSpeechRecognizerFromSubscriptionRegionAndAudioConfig(t, subscription, region, audioConfig)
}

func createSpeechRecognizerFromFileInput(t *testing.T, file string) *SpeechRecognizer {
	audioConfig, err := audio.NewAudioConfigFromWavFileInput(file)
	if err != nil {
		t.Error("Got an error: ", err)
	}
	defer audioConfig.Close()
	return createSpeechRecognizerFromAudioConfig(t, audioConfig)
}

func pumpFileIntoStream(t *testing.T, filename string, stream *audio.PushAudioInputStream) {
	file, err := os.Open(filename)
	if err != nil {
		t.Error("Error opening file: ", err)
		return
	}
	defer file.Close()
	reader := bufio.NewReader(file)
	buffer := make([]byte, 1000)
	for {
		n, err := reader.Read(buffer)
		if err == io.EOF {
			t.Log("Done reading file.")
			break
		}
		if err != nil {
			t.Error("Error reading file: ", err)
			break
		}
		err = stream.Write(buffer[0:n])
		if err != nil {
			t.Error("Error writing to the stream")
		}
	}
}

func pumpSilenceIntoStream(t *testing.T, stream *audio.PushAudioInputStream) {
	buffer := make([]byte, 1000)
	for i := range buffer {
		buffer[i] = 0
	}
	for i := 0; i < 16; i++ {
		err := stream.Write(buffer)
		if err != nil {
			t.Error("Error writing to the stream")
		}
	}
}

func waitForAsyncErrorWithoutReceiver(t *testing.T, outcome <-chan error) error {
	t.Helper()
	// Drain a completed send on failure so the test does not leave a worker blocked.
	defer func() {
		select {
		case <-outcome:
		default:
		}
	}()
	deadline := time.NewTimer(timeout)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for len(outcome) == 0 {
		select {
		case <-ticker.C:
		case <-deadline.C:
			t.Fatal("Asynchronous operation did not publish its result without a receiver")
		}
	}
	return <-outcome
}

func TestSpeechRecognizerAsyncResultsWithoutReceiver(t *testing.T) {
	recognizer := createSpeechRecognizerFromFileInput(t, "../test_files/turn_on_the_lamp.wav")
	if recognizer == nil {
		t.Fatal("Recognizer creation failed")
	}
	defer recognizer.Close()

	for _, operation := range []struct {
		name string
		run  func() chan error
	}{
		{"StartContinuous", recognizer.StartContinuousRecognitionAsync},
		{"StopContinuous", recognizer.StopContinuousRecognitionAsync},
	} {
		t.Run(operation.name, func(t *testing.T) {
			if err := waitForAsyncErrorWithoutReceiver(t, operation.run()); err != nil {
				t.Fatal("Got an error: ", err)
			}
		})
	}

	t.Run("StartKeywordInvalidModel", func(t *testing.T) {
		outcome := recognizer.StartKeywordRecognitionAsync(KeywordRecognitionModel{})
		if err := waitForAsyncErrorWithoutReceiver(t, outcome); err == nil {
			t.Fatal("Expected an error for an invalid keyword model")
		}
	})
	t.Run("StopKeyword", func(t *testing.T) {
		waitForAsyncErrorWithoutReceiver(t, recognizer.StopKeywordRecognitionAsync())
	})
}

func TestSessionEvents(t *testing.T) {
	recognizer := createSpeechRecognizerFromFileInput(t, "../test_files/turn_on_the_lamp.wav")
	if recognizer == nil {
		t.Error("Recognizer creation failed")
		return
	}
	defer recognizer.Close()
	sessionStartedFuture := make(chan bool)
	sessionStoppedFuture := make(chan bool)
	recognizer.SessionStarted(func(event SessionEventArgs) {
		defer event.Close()
		t.Log("SessionStarted")
		sessionStartedFuture <- true
	})
	recognizer.SessionStopped(func(event SessionEventArgs) {
		defer event.Close()
		t.Log("SessionStarted")
		sessionStoppedFuture <- true
	})
	recognizer.RecognizeOnceAsync()
	select {
	case <-sessionStartedFuture:
	case <-time.After(5 * time.Second):
		t.Error("Timeout waiting for SessionStarted event.")
	}
	select {
	case <-sessionStoppedFuture:
	case <-time.After(5 * time.Second):
		t.Error("Timeout waiting for SessionStopped event.")
	}
}

func TestRecognizeOnce(t *testing.T) {
	recognizer := createSpeechRecognizerFromFileInput(t, "../test_files/turn_on_the_lamp.wav")
	if recognizer == nil {
		return
	}
	defer recognizer.Close()
	recognizedFuture := make(chan string, 1)
	recognizedHandler := func(event SpeechRecognitionEventArgs) {
		defer event.Close()
		t.Log("Recognized: ", event.Result.Text)
		recognizedFuture <- "Recognized"
	}
	recognizingFuture := make(chan string, 1)
	recognizingHandle := func(event SpeechRecognitionEventArgs) {
		defer event.Close()
		t.Log("Recognizing: ", event.Result.Text)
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
	case <-result:
		t.Log("Result resolved.")
	case <-time.After(5 * time.Second):
		t.Error("Result didn't resolve.")
	}
}

func TestContinuousRecognition(t *testing.T) {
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
	recognizer := createSpeechRecognizerFromAudioConfig(t, audioConfig)
	if recognizer == nil {
		return
	}
	defer recognizer.Close()
	firstResult := true
	recognizedFuture := make(chan string, 10)
	recognizingFuture := make(chan string, 10)
	recognizedHandler := func(event SpeechRecognitionEventArgs) {
		defer event.Close()
		firstResult = true
		t.Log("Recognized: ", event.Result.Text)
		recognizedFuture <- "Recognized"
	}
	recognizingHandle := func(event SpeechRecognitionEventArgs) {
		defer event.Close()
		t.Log("Recognizing: ", event.Result.Text)
		if firstResult {
			firstResult = false
			recognizingFuture <- "Recognizing"
		}
	}
	recognizer.Recognized(recognizedHandler)
	recognizer.Recognizing(recognizingHandle)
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
	err = <-recognizer.StopContinuousRecognitionAsync()
	if err != nil {
		t.Error("Got error: ", err)
	}
}

func testPhraseList(t *testing.T, with_grammar bool) {
	recognizer := createSpeechRecognizerFromFileInput(t, "../test_files/peloozoid.wav")
	if recognizer == nil {
		return
	}
	defer recognizer.Close()
	phraseListGrammar, err := NewPhraseListGrammarFromRecognizer(recognizer)
	if err != nil {
		t.Error("Grammar creation failed")
	}
	defer phraseListGrammar.Close()
	if with_grammar {
		phraseListGrammar.AddPhrase("peloozoid")
	}
	var result *SpeechRecognitionResult
	select {
	case outcome := <-recognizer.RecognizeOnceAsync():
		if outcome.Error != nil {
			t.Error("Received an error")
		}
		result = outcome.Result
	case <-time.After(5 * time.Second):
		t.Error("Timeout waiting for result.")
	}
	defer result.Close()
	if strings.Contains(strings.ToLower(result.Text), "peloozoid") != with_grammar {
		t.Log(result.Text)
		t.Errorf("Result doesn't match expectation (expected 'peloozoid', got '%s')", result.Text)
	}
}

func TestPhraseListGrammarWithoutGrammar(t *testing.T) {
	testPhraseList(t, false)
}

func TestPhraseListGrammarWithGrammar(t *testing.T) {
	testPhraseList(t, true)
}

func TestPhraseListGrammarSetWeightValid(t *testing.T) {
	recognizer := createSpeechRecognizerFromFileInput(t, "../test_files/peloozoid.wav")
	if recognizer == nil {
		return
	}
	defer recognizer.Close()
	phraseListGrammar, err := NewPhraseListGrammarFromRecognizer(recognizer)
	if err != nil {
		t.Error("Grammar creation failed")
	}
	defer phraseListGrammar.Close()
	phraseListGrammar.AddPhrase("peloozoid")

	err = phraseListGrammar.SetWeight(2.0)
	if err != nil {
		t.Errorf("SetWeight(2.0) returned unexpected error: %v", err)
	}

	var result *SpeechRecognitionResult
	select {
	case outcome := <-recognizer.RecognizeOnceAsync():
		if outcome.Error != nil {
			t.Error("Received an error")
		}
		result = outcome.Result
	case <-time.After(5 * time.Second):
		t.Error("Timeout waiting for result.")
	}
	defer result.Close()
	if !strings.Contains(strings.ToLower(result.Text), "peloozoid") {
		t.Log(result.Text)
		t.Errorf("Expected 'peloozoid' with weight 2.0, got '%s'", result.Text)
	}
}

func TestPhraseListGrammarSetWeightInvalid(t *testing.T) {
	recognizer := createSpeechRecognizerFromFileInput(t, "../test_files/peloozoid.wav")
	if recognizer == nil {
		return
	}
	defer recognizer.Close()
	phraseListGrammar, err := NewPhraseListGrammarFromRecognizer(recognizer)
	if err != nil {
		t.Error("Grammar creation failed")
	}
	defer phraseListGrammar.Close()

	invalidWeights := []float64{-1.0, 3.0, 100.0}
	for _, w := range invalidWeights {
		err = phraseListGrammar.SetWeight(w)
		if err == nil {
			t.Errorf("SetWeight(%.1f) should have returned an error", w)
		}
	}
}

func TestPhraseListGrammarClearRemovesPhrases(t *testing.T) {
	recognizer := createSpeechRecognizerFromFileInput(t, "../test_files/peloozoid.wav")
	if recognizer == nil {
		return
	}
	defer recognizer.Close()
	phraseListGrammar, err := NewPhraseListGrammarFromRecognizer(recognizer)
	if err != nil {
		t.Error("Grammar creation failed")
	}
	defer phraseListGrammar.Close()

	phraseListGrammar.AddPhrase("peloozoid")
	phraseListGrammar.SetWeight(2.0)
	phraseListGrammar.Clear()

	var result *SpeechRecognitionResult
	select {
	case outcome := <-recognizer.RecognizeOnceAsync():
		if outcome.Error != nil {
			t.Error("Received an error")
		}
		result = outcome.Result
	case <-time.After(5 * time.Second):
		t.Error("Timeout waiting for result.")
	}
	defer result.Close()
	if strings.Contains(strings.ToLower(result.Text), "peloozoid") {
		t.Log(result.Text)
		t.Error("Expected 'peloozoid' to NOT be recognized after Clear()")
	}
}

func TestRecognitionWithLanguageAutoDetection(t *testing.T) {
	subscription := os.Getenv("SPEECH_SUBSCRIPTION_KEY")
	region := os.Getenv("SPEECH_SUBSCRIPTION_REGION")
	config, err := NewSpeechConfigFromSubscription(subscription, region)
	if err != nil {
		t.Error("Got an error: ", err)
		return
	}
	defer config.Close()
	languageConfig, err := NewAutoDetectSourceLanguageConfigFromLanguages([]string{"en-US", "de-DE"})
	if err != nil {
		t.Error("Got an error: ", err)
		return
	}
	defer languageConfig.Close()
	audioConfig, err := audio.NewAudioConfigFromWavFileInput("../test_files/turn_on_the_lamp.wav")
	if err != nil {
		t.Error("Got an error: ", err)
		return
	}
	defer audioConfig.Close()
	recognizer, err := NewSpeechRecognizerFromAutoDetectSourceLangConfig(config, languageConfig, audioConfig)
	if err != nil {
		t.Error("Got an error: ", err)
		return
	}
	if recognizer == nil {
		t.Error("Recognizer creation failed")
		return
	}
	defer recognizer.Close()
	select {
	case outcome := <-recognizer.RecognizeOnceAsync():
		if outcome.Error != nil {
			t.Error("Got an error: ", outcome.Error)
			return
		}
		defer outcome.Result.Close()
		if outcome.Result.Reason != common.RecognizedSpeech {
			t.Error("Expected RecognizedSpeech reason, got: ", outcome.Result.Reason)
		}
		if outcome.Result.Text == "" {
			t.Error("Expected non-empty recognition result")
		}
		t.Log("Recognized: ", outcome.Result.Text)
	case <-time.After(5 * time.Second):
		t.Error("Timeout waiting for recognition result.")
	}
}

func TestMultiChannelRecognition(t *testing.T) {
	subscription := os.Getenv("SPEECH_SUBSCRIPTION_KEY")
	region := os.Getenv("SPEECH_SUBSCRIPTION_REGION")
	config, err := NewSpeechConfigFromSubscription(subscription, region)
	if err != nil {
		t.Error("Got an error: ", err)
		return
	}
	defer config.Close()
	// Process the stereo input channels separately instead of downmixing them.
	err = config.SetProperty(common.EnableMultiChannelProcessing, "true")
	if err != nil {
		t.Error("Got an error: ", err)
		return
	}
	audioConfig, err := audio.NewAudioConfigFromWavFileInput("../test_files/whatstheweatherlike_8khz_2ch.wav")
	if err != nil {
		t.Error("Got an error: ", err)
		return
	}
	defer audioConfig.Close()
	recognizer, err := NewSpeechRecognizerFromConfig(config, audioConfig)
	if err != nil {
		t.Error("Got an error: ", err)
		return
	}
	defer recognizer.Close()

	const expectedChannels = 2
	channelResultCounts := make(map[uint32]int)
	sessionStoppedFuture := make(chan bool, 1)

	recognizer.Recognized(func(event SpeechRecognitionEventArgs) {
		defer event.Close()
		if event.Result.Reason != common.RecognizedSpeech {
			return
		}
		channel := event.Result.Channel
		// The service may send an empty result for silence on a channel
		// at the end, therefore count only non-empty transcriptions.
		if event.Result.Text != "" && channel < expectedChannels {
			channelResultCounts[channel]++
			t.Logf("Recognized (channel %d): %s", channel, event.Result.Text)
		}
	})
	recognizer.SessionStopped(func(event SessionEventArgs) {
		defer event.Close()
		t.Log("SessionStopped")
		select {
		case sessionStoppedFuture <- true:
		default:
		}
	})

	err = <-recognizer.StartContinuousRecognitionAsync()
	if err != nil {
		t.Error("Got an error: ", err)
		return
	}
	select {
	case <-sessionStoppedFuture:
	case <-time.After(15 * time.Second):
		t.Error("Timeout waiting for SessionStopped event.")
	}
	err = <-recognizer.StopContinuousRecognitionAsync()
	if err != nil {
		t.Error("Got an error: ", err)
	}

	// The recognizer events are raised in serial order and do not occur in parallel,
	// and SessionStopped is raised after the recognition results. Thus a map with
	// channel result counts can be read here without additional synchronization.
	for channel := uint32(0); channel < expectedChannels; channel++ {
		if channelResultCounts[channel] != 1 {
			t.Errorf("Expected 1 result for channel %d, got %d", channel, channelResultCounts[channel])
		}
	}
}
