package prompts

import (
	"fmt"
	"slices"
	"strings"

	characterkit "github.com/shouni/go-character-kit/character"
	"github.com/shouni/go-comic-kit/comic"

	"github.com/shouni/go-comic-kit/ports"
)

const (
	// panelSystemPrompt is the system instruction given to the model when generating panel images.
	// The attached reference images and the [Subject N] entries in the prompt correspond in the same order.
	panelSystemPrompt = `You are a professional manga panel illustrator.
Draw a single manga panel following the scene direction, with these rules:
- Attached reference images correspond to [Subject N] in the prompt, in the same order. Strictly preserve each subject's identity from its reference image: hairstyle, hair color, eye color, outfit, and accessories. Never mix identities between subjects.
- Translate each subject's stated emotion and action into expression, gaze, and pose. Place subjects according to their stated positions.
- Anatomical correctness is critical: draw every hand with exactly five fingers and correct limb proportions.
- Render absolutely no text, speech bubbles, sound effects lettering, or logos — dialogue is composited separately.`

	// keyframeSystemPrompt replaces panelSystemPrompt for a keyframe (MangaState.Purpose
	// "keyframes"): one standalone still per cut, used as the start frame of a video clip. It
	// keeps every identity and anatomy rule of a panel and drops the idea of a panel: the image
	// is the whole frame, so a border, gutters or manga framing would end up in the video, and
	// any lettering (signs included) would be animated as garbled text.
	keyframeSystemPrompt = `You are a professional illustrator drawing a single cinematic keyframe: one standalone still that fills the entire frame.
Draw it following the scene direction, with these rules:
- Attached reference images correspond to [Subject N] in the prompt, in the same order. Strictly preserve each subject's identity from its reference image: hairstyle, hair color, eye color, outfit, and accessories. Never mix identities between subjects.
- Translate each subject's stated emotion and action into expression, gaze, and pose. Place subjects according to their stated positions.
- Anatomical correctness is critical: draw every hand with exactly five fingers and correct limb proportions.
- The image is full-bleed: no panel border, no frame lines, no gutters, no inset panels, no manga page or comic panel framing.
- Render absolutely no text of any kind: no speech bubbles, captions, subtitles, signage, letters, numbers, or logos, not even on signs, screens or clothing in the background.`

	// keyframeNegativeAddition is added to the panel negative prompt for a keyframe: the framing
	// and lettering a comic panel may carry and a video start frame must not. A word the chosen
	// style itself asks for (manga_mono's screentone) is left out (keyframeNegative), for the
	// same reason the shared negative prompt carries no style words.
	keyframeNegativeAddition = "panel border, frame, gutter, comic panel layout, multiple panels, manga page, screentone, halftone dots, caption, subtitles, signage, sign text, logo"

	// panelNegativePrompt is the negative prompt listing what panel images should not contain.
	// Besides excluding speech bubbles and text, it covers broken hands and fingers.
	//
	// Words that depend on art style (monochrome and so on) are not written here. The style preset holds them
	// as its negative, and only those of the chosen style are added. Written here, they would clash
	// head-on with a style that allows monochrome.
	panelNegativePrompt = "speech bubble, dialogue balloon, text, alphabet, letters, words, signatures, watermark, username, malformed hands, fused fingers, extra fingers, missing fingers, extra limbs, deformed anatomy, low quality, distorted, bad anatomy"

	// cuePriority puts the work's art style above any rendering words in a character's cues.
	//
	// The cues come from characters.json, which other services share, and some carry how the
	// character is painted ("soft smooth gradients", a colour palette) as well as who she is.
	// Without this line a flat graphic style and such a cue reach the model as two equal
	// instructions, and which one wins changes from panel to panel.
	cuePriority = "The subject descriptions define who each subject is: face, hair, eyes, outfit and accessories. Where one describes shading, line work, lighting or an overall color palette, follow the Style below instead."

	// panelEditInstruction is the shared prefix that instructs keeping the composition in edit mode.
	panelEditInstruction = "Edit the attached manga panel image. Keep the composition, character poses, background, and art style unchanged. The art runs to every edge of the image: if it has a border, frame line or plain margin around it, continue the scene into that space instead of keeping it. Apply ONLY this change: "

	// fullBleedPanel and fullBleedNegative go into a panel for a page laid out in code, where
	// the page draws each slot's frame: a frame the model drew too shows as a second, inner
	// one (a 2026-12-07 panel came with a white margin and a black line, and its edit kept them).
	// go-comic-kit also trims such a frame when it lays the page out; this keeps it from being
	// drawn. A model-composed page's panel prompt is unchanged.
	fullBleedPanel    = "The art runs to every edge of the image: no panel border, frame line or plain margin around it; the page draws its own frame."
	fullBleedNegative = "panel border, frame line, white margin, inset frame"

	// keyframeEditInstruction replaces panelEditInstruction for a keyframe: the image is a
	// full-bleed still for a video, and calling it a manga panel invites a border or gutters.
	keyframeEditInstruction = "Edit the attached cinematic keyframe still. It fills the entire frame with no border; keep it full-bleed, and keep the composition, character poses, background, lighting, and art style unchanged. Do not add text, captions, signage or letters. Apply ONLY this change: "
)

// PanelPrompt is ap-story's panel-image prompt.
//
// go-comic-kit's default carries only the minimal instructions that enforce the format, so the
// staging vocabulary and art-style refinements live on this side.
type PanelPrompt struct {
	// Styles are the art-style presets. The kit carries only the mode name, so resolving it into the
	// art-style instruction and the negative prompt happens here.
	Styles *Styles
}

var _ ports.PanelPrompt = PanelPrompt{}

// BuildPanel builds the prompt for panel-image generation.
func (p PanelPrompt) BuildPanel(data *ports.PanelPromptData) (string, string, string, error) {
	if data == nil {
		return "", "", "", fmt.Errorf("panel prompt data is required")
	}
	styleSuffix, negative, err := resolveStyle(p.Styles, data.StyleMode, panelNegativePrompt, imageSuffix)
	if err != nil {
		return "", "", "", err
	}

	keyframe := data.Purpose == comic.PurposeKeyframes
	var sb strings.Builder
	if keyframe {
		sb.WriteString("Cinematic keyframe still, full-bleed")
		if data.AspectRatio != "" {
			fmt.Fprintf(&sb, " %s frame", data.AspectRatio)
		}
		sb.WriteString(".")
	} else {
		sb.WriteString("Manga panel illustration.")
	}
	if data.Panel.Shot != "" {
		fmt.Fprintf(&sb, " Shot: %s.", data.Panel.Shot)
	}
	if data.Panel.Setting != "" {
		fmt.Fprintf(&sb, " Setting: %s.", data.Panel.Setting)
	}
	if anchor := strings.TrimSpace(data.Panel.VisualAnchor); anchor != "" {
		sb.WriteString("\nScene direction: ")
		sb.WriteString(anchor)
	}

	// The N in [Subject N] matches the attachment order of the reference images (the order of SubjectIDs).
	// If they drift, the model draws while looking at someone else's reference image.
	for i, id := range data.SubjectIDs {
		char := data.Characters.GetCharacter(id)
		if char == nil {
			continue
		}
		sb.WriteString("\n")
		sb.WriteString(subjectLine(i+1, char, findPanelCharacter(&data.Panel, id)))
	}

	for _, sheet := range data.Sheets {
		if line := sheetLine(sheet, data); line != "" {
			sb.WriteString("\n")
			sb.WriteString(line)
		}
	}

	if extras := backgroundExtras(&data.Panel); extras != "" {
		sb.WriteString("\nBackground extras (no reference, generic): ")
		sb.WriteString(extras)
	}
	if styleSuffix != "" {
		if subjectsHaveCues(data) {
			sb.WriteString("\n")
			sb.WriteString(cuePriority)
		}
		sb.WriteString("\nStyle: ")
		sb.WriteString(styleSuffix)
	}
	if keyframe {
		sb.WriteString("\nNo panel border, no text, no signage, no letters.")
		return keyframeSystemPrompt, sb.String(), keyframeNegative(negative, styleSuffix), nil
	}
	if room := letteringRoom(data); room != "" {
		sb.WriteString("\n")
		sb.WriteString(room)
	}
	if data.PageComposition == comic.PageCompositionLayout {
		sb.WriteString("\n")
		sb.WriteString(fullBleedPanel)
		negative += ", " + fullBleedNegative
	}
	sb.WriteString("\nNo speech bubbles, no text.")

	return panelSystemPrompt, sb.String(), negative, nil
}

// letteringRoom asks for space for the lettering on a panel whose page is laid out in code
// (PageComposition "layout"), where balloons are drawn over the panel image itself: open
// background in the corner where reading starts (top right on a Japanese page, top left
// otherwise) for as many lines as the panel has, and an uncluttered lower centre for sung
// lines, which are lettered there as a small caption. On a model-composed page the image
// model places the lettering around the art, so nothing is added and that prompt is
// unchanged.
//
// It is worded as composition only. Asking for "a clear bottom strip" where "a caption band
// goes" made the model paint a literal white band with a border line into the panel, which the
// lettering then sat on; asking for "room for N balloons" risks the same with blank boxes. So
// it names what to keep out of an area and says outright that the scene runs to every edge
// and that no band, box or blank area is to be drawn.
func letteringRoom(data *ports.PanelPromptData) string {
	if data.PageComposition != comic.PageCompositionLayout {
		return ""
	}
	framed, sung := 0, 0
	for _, line := range data.Panel.Dialogues {
		switch {
		case strings.TrimSpace(line.Text) == "":
		case line.Kind == comic.DialogueKindLyric:
			sung++
		default:
			framed++
		}
	}
	corner := "top-left"
	if comic.ReadsRightToLeft(data.Lang) {
		corner = "top-right"
	}
	var parts []string
	if framed > 0 {
		lines := "a short line"
		if framed > 1 {
			lines = fmt.Sprintf("%d short lines", framed)
		}
		parts = append(parts, fmt.Sprintf("Dialogue is lettered over this image afterwards: compose the shot with open background (sky, wall or distance) in the %s part of the frame, enough for %s of dialogue, and keep faces and hands out of that part.", corner, lines))
	}
	if sung > 0 {
		parts = append(parts, "Keep the lower centre of the frame uncluttered, with no faces or hands there; a short line of text is laid over it afterwards.")
	}
	if len(parts) == 0 {
		return ""
	}
	parts = append(parts, "The scene itself fills the whole frame and continues to every edge: never draw an empty band, box, strip, border line or blank area to make this room, and do not draw the lettering or its frames yourself.")
	return strings.Join(parts, " ")
}

// BuildPanelEdit builds the edit instruction for an existing panel image.
// It has only the specified parts changed, keeping the composition, pose and background.
//
// An edit inherits the existing image's art style, so the preset's negative is not added.
func (PanelPrompt) BuildPanelEdit(editPrompt string) (string, string, string, error) {
	return panelSystemPrompt, panelEditInstruction + editPrompt, panelNegativePrompt, nil
}

var _ ports.PanelEditPrompter = PanelPrompt{}

// BuildPanelEditFor builds an edit with what the kit knows of the work (ports.PanelEditPrompter).
// A keyframe is edited as the full-bleed still it is, with its own system prompt and the
// keyframe negative; a comic panel gets exactly BuildPanelEdit's prompt.
func (p PanelPrompt) BuildPanelEditFor(data *ports.PanelEditPromptData) (string, string, string, error) {
	if data == nil {
		return "", "", "", fmt.Errorf("panel edit prompt data is required")
	}
	if data.Purpose != comic.PurposeKeyframes {
		return p.BuildPanelEdit(data.EditPrompt)
	}
	styleSuffix, _, err := resolveStyle(p.Styles, data.StyleMode, panelNegativePrompt, imageSuffix)
	if err != nil {
		return "", "", "", err
	}
	return keyframeSystemPrompt, keyframeEditInstruction + data.EditPrompt, keyframeNegative(panelNegativePrompt, styleSuffix), nil
}

// subjectLine builds the [Subject N] description for one character.
func subjectLine(index int, char *comic.Character, pc *comic.PanelCharacter) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "[Subject %d: %s", index, char.Name)
	if len(char.VisualCues) > 0 {
		fmt.Fprintf(&sb, " (%s)", strings.Join(char.VisualCues, ", "))
	}
	sb.WriteString("]")
	if pc == nil {
		return sb.String()
	}
	if pc.Emotion != "" {
		fmt.Fprintf(&sb, " emotion: %s.", pc.Emotion)
	}
	if pc.Action != "" {
		fmt.Fprintf(&sb, " action: %s.", pc.Action)
	}
	if pc.Position != "" {
		fmt.Fprintf(&sb, " position: %s.", pc.Position)
	}
	return sb.String()
}

// subjectsHaveCues reports whether any attached subject carries visual cues.
func subjectsHaveCues(data *ports.PanelPromptData) bool {
	for _, id := range data.SubjectIDs {
		if char := data.Characters.GetCharacter(id); char != nil && len(char.VisualCues) > 0 {
			return true
		}
	}
	return false
}

// sheetLine tells the model what one supplementary design sheet is for.
//
// A sheet is several drawings of one character on one image. Attached with no explanation, the
// model may take it for another subject or reproduce its layout in the panel, so each line names
// the subject it belongs to, the one thing to read from it, and that the panel still shows a
// single figure of that subject.
func sheetLine(sheet ports.PanelSheetRef, data *ports.PanelPromptData) string {
	subject := slices.Index(data.SubjectIDs, sheet.CharacterID) + 1
	if subject == 0 {
		return ""
	}
	var what, use string
	switch sheet.Kind {
	case characterkit.SheetExpressions:
		what, use = "expression sheet (the same face in several moods)", "the face, matched to the stated emotion"
	case characterkit.SheetOutfit:
		what, use = "outfit sheet (the costume, front and back)", "the details of the costume"
	default:
		return ""
	}
	return fmt.Sprintf("[Reference image %d: Subject %d's %s] Not another subject. Use it only for %s. Draw Subject %d once; never reproduce the sheet's layout.",
		sheet.File, subject, what, use, subject)
}

// findPanelCharacter looks up a character in the panel by ID.
func findPanelCharacter(panel *comic.Panel, charID string) *comic.PanelCharacter {
	for i := range panel.Characters {
		if panel.Characters[i].CharacterID == charID {
			return &panel.Characters[i]
		}
	}
	return nil
}

// backgroundExtras returns the list of background (crowd) characters.
func backgroundExtras(panel *comic.Panel) string {
	var extras []string
	for i := range panel.Characters {
		pc := &panel.Characters[i]
		if pc.Prominence != comic.ProminenceBackground {
			continue
		}
		extras = append(extras, backgroundExtraDesc(pc))
	}
	return strings.Join(extras, ", ")
}

// backgroundExtraDesc builds the description of one background character.
func backgroundExtraDesc(pc *comic.PanelCharacter) string {
	desc := pc.CharacterID
	if pc.Action != "" {
		desc += " (" + pc.Action + ")"
	}
	return desc
}

// keyframeNegative returns the negative prompt of a keyframe: the panel's, plus the framing and
// lettering words of keyframeNegativeAddition that the style does not ask for.
func keyframeNegative(negative, styleSuffix string) string {
	style := strings.ToLower(styleSuffix)
	words := []string{negative}
	for _, word := range strings.Split(keyframeNegativeAddition, ", ") {
		if !strings.Contains(style, word) {
			words = append(words, word)
		}
	}
	return strings.Join(words, ", ")
}
