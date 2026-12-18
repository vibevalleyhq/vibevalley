package media

import (
	"context"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
)

func (pg *Page) studioVisible() bool {
	pg.mu.Lock()
	defer pg.mu.Unlock()
	return pg.StudioOpen
}
func (pg *Page) openStudio(s *shell.Shell, kind string) {
	pg.mu.Lock()
	pg.StudioOpen = true
	pg.mu.Unlock()
	pg.studioKind.Set(kind)
	pg.markViewDirty(s)
}

type studioTask struct {
	kind, label         string
	prompt, voice, file bool
	consent             string
}

func studioTasks() []studioTask {
	return []studioTask{
		{kind: "image", label: locales.MediaGenerateImage(), prompt: true},
		{kind: "import", label: locales.MediaImportExisting(), file: true},
		{kind: "transcribe", label: locales.MediaTranscribe(), file: true, consent: locales.MediaPermitAudio()},
		{kind: "speech", label: locales.MediaGenerateSpeech(), prompt: true, voice: true},
		{kind: "dialogue", label: locales.MediaDialogue(), prompt: true, voice: true},
		{kind: "design", label: locales.MediaDesignVoice(), prompt: true},
		{kind: "clone", label: locales.MediaCloneVoice(), file: true, voice: true, consent: locales.MediaPermitVoice()},
		{kind: "understand", label: locales.MediaUnderstand(), prompt: true, file: true, consent: locales.MediaPermitMedia()},
		{kind: "authorize", label: locales.MediaAuthorizeUpload(), prompt: true, file: true, consent: locales.MediaPermitMedia()},
		{kind: "adopt", label: locales.MediaAdoptInput(), file: true},
	}
}

func (pg *Page) renderCreateStudio(p design.Palette, s *shell.Shell) {
	tasks := studioTasks()
	opts := make([]design.SelectOption, 0, len(tasks))
	for _, t := range tasks {
		opts = append(opts, design.SelectOption{Label: t.label, Value: t.kind})
	}
	myui.Column().Label("media-create-studio").Style(style.Width(style.Fill), style.Padding(16), style.Gap(10), style.Background(p.Side), style.Radius(design.DefaultRadii.LG), style.MarginBottom(16)).Children(func() {
		design.Text(locales.MediaTaskType(), design.RoleMuted, p)
		design.Select(pg.studioKind, nil, opts, locales.MediaTaskType(), p).Disabled(pg.busy)
		myui.Dynamic(func() {
			kind := pg.studioKind.Get()
			for _, task := range tasks {
				if task.kind == kind {
					pg.renderInputs(p, s, task)
					return
				}
			}
		})
	})
}

func (pg *Page) renderInputs(p design.Palette, s *shell.Shell, task studioTask) {
	reply, secondVoice := myui.NewSignal(""), myui.NewSignal("")
	consent := myui.NewSignal(false)
	channel := myui.NewSignal("")
	field := func(label, id string, value *myui.Signal[string]) {
		design.Text(label, design.RoleMuted, p)
		design.TextField(value, label, p).Label(id).Style(style.Width(style.Fill), style.MinWidth(0)).Disabled(pg.busy)
	}
	if task.prompt {
		promptLabel := locales.MediaPromptLabel()
		if task.kind == "dialogue" {
			promptLabel = locales.MediaFirstLine()
		}
		design.Text(promptLabel, design.RoleMuted, p)
		design.Textarea(pg.PromptInput, design.TextareaOptions{Label: "media-prompt", MinHeight: 76, MaxHeight: 176}, p).Disabled(pg.busy)
		if task.kind == "image" {
			design.Text("1024 × 1024 px · 1:1", design.RoleMuted, p)
		}
	}
	if task.kind == "design" {
		field(locales.MediaDesignInstructions(), "media-instruction", pg.instruction)
	}
	if task.voice || task.kind == "design" {
		design.ActionButtonWithIcon("plug", locales.MediaVerifyMoss(), design.ButtonGhost, p).OnClick(func() {
			pg.callOp(s, protocol.EndpointVoiceMossVerify.Op(), nil, locales.MediaMossVoiceVerificationRequested())
		})
	}
	if task.voice {
		label := locales.MediaVoiceId()
		if task.kind == "dialogue" {
			label = locales.MediaFirstVoice()
		}
		field(label, "media-voice", pg.VoiceInput)
		if task.kind == "dialogue" {
			design.Divider(p)
			field(locales.MediaSecondLine(), "media-reply", reply)
			field(locales.MediaSecondVoice(), "media-second-voice", secondVoice)
		}
	}
	if task.file {
		title := locales.MediaFilePathOrAttachment()
		if task.kind == "transcribe" || task.kind == "clone" {
			title = locales.MediaAudioSource()
		}

		myui.Row().Style(style.Gap(8), style.Align(style.Center), style.Wrap(true)).Children(func() {
			design.ActionButton(locales.MediaChooseLocal(), design.ButtonSecondary, p).Disabled(pg.busy).OnClick(func() {
				s.PickFilesAsync(title, false, func(paths []string) {
					if len(paths) > 0 {
						pg.PathInput.Set(paths[0])
					}
				})
			})
			myui.Text(func() string {
				v := strings.TrimSpace(pg.PathInput.Get())
				if v == "" {
					return ""
				}
				return filepath.Base(v)
			}).Style(style.MinWidth(0), style.Grow(1), style.SingleLine(true), style.TextColor(p.Ink))
		})
		field(title, "media-input-path", pg.PathInput)
		if task.consent != "" {
			myui.Watch(func() string { return pg.PathInput.Get() }, func(string, string) { consent.Set(false) })
			design.Checkbox(consent, task.consent, p).Label("media-consent").Disabled(func() bool { return pg.busy.Get() || strings.TrimSpace(pg.PathInput.Get()) == "" })
		}
	}
	if task.kind == "authorize" {
		var options []design.SelectOption
		if collab := s.Bridge.Collab(); collab != nil && collab.Chat != nil {
			for _, ch := range collab.Chat.Channels {
				if ch.Archived != nil || ch.Type != protocol.ChannelTypeChannel || ch.Id == "" {
					continue
				}
				label := ch.Id
				if ch.Name != nil {
					label = *ch.Name
				}
				options = append(options, design.SelectOption{Label: "#" + label, Value: ch.Id})
			}
		}
		design.Select(channel, nil, options, locales.ShareChooseChannel(), p)
	}
	read := func() studioDraft {
		return studioDraft{reply: strings.TrimSpace(reply.Get()), secondVoice: strings.TrimSpace(secondVoice.Get()), kind: task.kind, prompt: strings.TrimSpace(pg.PromptInput.Get()), voice: strings.TrimSpace(pg.VoiceInput.Get()), path: strings.TrimSpace(pg.PathInput.Get()), instruction: strings.TrimSpace(pg.instruction.Get()), channel: channel.Get(), consent: consent.Get()}
	}
	myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(8)).Children(func() {
		design.ActionButton(task.label, design.ButtonPrimary, p).Label("media-submit").Disabled(func() bool { return pg.busy.Get() || !read().valid(task) }).OnClick(func() {
			d := read()
			if d.valid(task) && !pg.busy.Peek() && !s.Disconnected() {
				pg.create(s, d)
			}
		})
		if task.kind == "image" {
			design.ActionButton(locales.MediaExample(), design.ButtonGhost, p).Disabled(func() bool { return pg.busy.Get() || strings.TrimSpace(pg.PromptInput.Get()) != "" }).OnClick(func() { pg.PromptInput.Set(locales.MediaExampleText()) })
		}
		myui.Show(pg.busy.Get, func() { design.Spinner(14, p.Muted) })
	})
}

type studioDraft struct {
	reply, secondVoice                              string
	kind, prompt, voice, path, instruction, channel string
	consent                                         bool
}

func (d studioDraft) valid(t studioTask) bool {
	return (t.kind != "dialogue" || (d.reply == "" && d.secondVoice == "") || (d.reply != "" && d.secondVoice != "")) && (!t.file || d.path != "") && (!t.prompt || d.prompt != "") && (!t.voice || d.voice != "") && (t.consent == "" || d.consent) && (t.kind != "design" || d.instruction != "") && (t.kind != "authorize" || d.channel != "")
}

func (pg *Page) create(s *shell.Shell, d studioDraft) {
	pg.busy.Set(true)
	s.RunBackground("media-create", func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		msg, err := pg.submitDraft(ctx, s, d)
		s.Host.Update(func() {
			if err == nil && (d.kind == "import" || d.kind == "adopt") {
				pg.mu.Lock()
				pg.Filter = FilterAll
				pg.StudioOpen = false
				pg.mu.Unlock()
				pg.Search.Set("")
				pg.PathInput.Set("")
			}
			if err == nil && d.kind == "import" {
				pg.loadLibrary(s)
			}
			pg.finish(s, err, msg)
		})
	})
}

func librarySource(path string) protocol.LibraryAddRequest {
	if data, err := hex.DecodeString(path); err == nil && len(data) == 32 {
		return protocol.LibraryAddRequest{Attachment: &path}
	}
	return protocol.LibraryAddRequest{Path: &path}
}

func (pg *Page) submitDraft(ctx context.Context, s *shell.Shell, d studioDraft) (string, error) {
	run := func(op protocol.EndpointId, payload any, msg string) (string, error) {
		_, err := s.Bridge.Call(ctx, op.Op(), payload)
		return msg, err
	}
	if d.kind == "image" {
		if strings.TrimSpace(d.prompt) == "" {
			return "", errMediaSetup
		}
		return run(protocol.EndpointMediaImageCreate, protocol.MediaImageRequest{Id: pg.nextID("img"), Prompt: d.prompt, Format: protocol.MediaImageFormatText, Width: 1024, Height: 1024}, locales.MediaImageJobSubmitted())
	}
	if d.kind == "import" {
		return run(protocol.EndpointLibraryItemAdd, librarySource(d.path), locales.MediaAddedToLibrary())
	}
	var binding *protocol.ProviderBinding
	var revision int64
	if d.kind != "adopt" {
		status, err := shell.CallServer[protocol.ProviderStatus](ctx, s, protocol.EndpointProviderGet, nil)
		if err != nil {
			return "", err
		}
		switch d.kind {
		case "speech", "clone":
			binding = status.Speech
		case "design":
			binding = status.VoiceDesign
		case "dialogue":
			binding = status.Speakers
		case "transcribe":
			binding = status.Transcription
		case "understand", "authorize":
			binding = status.Understanding
		}
		if binding == nil || binding.Connection == "" {
			return locales.MediaMissingBinding(), errMediaSetup
		}
		revision = status.Revision
	}
	var id string
	switch d.kind {
	case "transcribe", "clone", "understand", "authorize", "adopt":
		if (d.kind != "adopt" && !d.consent) || d.path == "" {
			return locales.MediaInvalidSource(), errMediaSetup
		}
		// Adopt only the chosen input. Transcribing a recording must not add it to the library.
		var attachment string
		if ref := librarySource(d.path); ref.Attachment != nil {
			attachment = *ref.Attachment
		} else {
			file, err := shell.CallServer[protocol.Attachment](ctx, s, protocol.EndpointAttachmentImportPath, protocol.AttachmentImportPathInput{Path: d.path})
			if err != nil || file.Id == "" {
				return locales.MediaInvalidSource(), errMediaSetup
			}
			attachment = file.Id
		}
		input, err := shell.CallServer[protocol.MediaInput](ctx, s, protocol.EndpointMediaInputAdopt, protocol.MediaInputAdoptInput{Attachment: attachment})
		if err != nil || input.Id == "" || input.Phase != protocol.MediaInputPhaseReady {
			return locales.MediaInvalidSource(), errMediaSetup
		}
		if (d.kind == "transcribe" || d.kind == "clone") && (input.Kind != protocol.MediaInputKindAudio || !strings.HasPrefix(strings.ToLower(input.Mime), "audio/")) {
			return locales.MediaNeedAudio(), errMediaSetup
		}
		if d.kind == "adopt" {
			return locales.MediaAttachmentAdoptedAsMedia(), nil
		}
		id = input.Id
	}
	conn := binding.Connection
	switch d.kind {
	case "speech":
		return run(protocol.EndpointMediaSpeechCreate, protocol.MediaSpeechRequest{Id: pg.nextID("tts"), Connection: conn, Revision: revision, Text: d.prompt, Voice: d.voice, Format: protocol.MediaAudioFormatMp3}, locales.MediaSpeechJobSubmitted())
	case "dialogue":
		request := protocol.MediaSpeakersRequest{Id: pg.nextID("dlg"), Connection: conn, Revision: revision, Speakers: []protocol.MediaSpeakersRequestSpeakers{{Id: "s1", Voice: d.voice}}, Segments: []protocol.MediaSpeakersRequestSegments{{Speaker: "s1", Text: d.prompt}}, Format: protocol.MediaAudioFormatMp3}
		if d.reply != "" {
			request.Speakers = append(request.Speakers, protocol.MediaSpeakersRequestSpeakers{Id: "s2", Voice: d.secondVoice})
			request.Segments = append(request.Segments, protocol.MediaSpeakersRequestSegments{Speaker: "s2", Text: d.reply})
		}
		return run(protocol.EndpointMediaDialogueCreate, request, locales.MediaDialogueJobSubmitted())
	case "design":
		return run(protocol.EndpointMediaVoiceDesignCreate, protocol.MediaVoiceDesignRequest{Id: pg.nextID("vd"), Connection: conn, Revision: revision, Text: d.prompt, Instruction: d.instruction, Format: protocol.MediaAudioFormatWav}, locales.MediaVoiceDesignJobSubmitted())
	case "clone":
		return run(protocol.EndpointMediaCloneCreate, protocol.MediaCloneRequest{Id: pg.nextID("clone"), Connection: conn, Revision: revision, Input: id, Name: &d.voice, Consent: protocol.LitTrue{}}, locales.MediaVoiceCloneJobSubmitted())
	case "transcribe":
		return run(protocol.EndpointMediaTranscriptionCreate, protocol.MediaTranscriptionRequest{Id: pg.nextID("asr"), Connection: conn, Revision: revision, Input: id, AllowUpload: protocol.LitTrue{}}, locales.MediaTranscriptionJobSubmitted())
	case "understand":
		return run(protocol.EndpointMediaUnderstandingCreate, protocol.MediaUnderstandingRequest{Id: pg.nextID("und"), Connection: conn, Revision: revision, Prompt: d.prompt, Inputs: []string{id}, AllowUpload: protocol.LitTrue{}, MaxOutputTokens: 1024}, locales.MediaUnderstandingJobSubmitted())
	case "authorize":
		return run(protocol.EndpointMediaUnderstandingAuthorize, protocol.MediaUnderstandingAuthorizationRequest{Id: pg.nextID("auth"), Connection: conn, Revision: revision, Prompt: d.prompt, Inputs: []string{id}, Channel: d.channel, AllowUpload: protocol.LitTrue{}, MaxOutputTokens: 1024}, locales.MediaUnderstandingUploadAuthorized())
	}
	return "", errMediaSetup
}

var errMediaSetup = errors.New("media setup required")
