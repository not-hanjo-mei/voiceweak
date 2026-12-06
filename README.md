# voiceweak

Standalone, pure-Go (`CGO_ENABLED=0`) offline TTS engine — cross-platform across Linux, macOS, and Windows.

One binary provides four interfaces:

- **CLI** — `voiceweak say`, `voicebanks`, `emotions`, `install`, `install-dic`, `config`
- **HTTP API** — `voiceweak serve` (OpenAI-compatible `POST /v1/audio/speech`)
- **TUI** — `voiceweak tui` (Charm `bubbletea` with mouse support & `zh`/`ja`/`en` i18n)
- **GUI** — `voiceweak gui` (native GPU-rendered Material Design 3 via `mygo/ui`, zero webview)

## Quick start

```bash
# Build (pure Go, no CGO)
CGO_ENABLED=0 go build -o voiceweak ./cmd/voiceweak

# Install voicebank (.ovpk) and MeCab UniDic dictionary (SVDS or standard matrix.bin)
./voiceweak install 邪神ちゃん.ovpk
./voiceweak install-dic /path/to/dic

# List voicebanks & emotion keys
./voiceweak voicebanks
./voiceweak emotions -n "Kasane Teto"

# Synthesize (wav / flac / pcm built-in; mp3 / opus / ogg / aac via ffmpeg)
./voiceweak say -n Jashinchan -s "こんにちは！" -o out.wav
./voiceweak say -n "Kasane Teto" \
  -s "[sweet=90]おはよう！[pause=300ms][whisper=90,speed=88]実はね、内緒の話があるんだ…" \
  -o teto.flac

# Launch TUI / GUI / OpenAI-compatible HTTP server
./voiceweak tui
./voiceweak gui
./voiceweak serve --addr 127.0.0.1:8080
```

## Inline Tags (Emotion, Prosody & Pause)

Inline tags work across **CLI, TUI, GUI, and `/v1/audio/speech`** by default (disable via `--tags=false`, `config.json` `"inline_tags": false`, or API `"inline_tags": false`).

All voicebank emotions are injected per-phone and per-frame in a **single synthesis pass** — MeCab keeps complete sentence tokenization and accent sandhi, adjacent mid-speech transitions are smoothed (~60 ms raised-cosine ramp), and pauses stay crisp without bleeding styles across silence.

### Syntax

| Tag | Description |
| --- | --- |
| `[happy]` | Set emotion to **100%** (omitted value defaults to `100`) |
| `[happy=80]` / `[happy=80%]` | Emotion mix percentage (`0..100`, optional `%`, applied as-is) |
| `[sweet=80]` | Prefix-stripped shorthand (matches suffix after first `-` when unambiguous, e.g. `sweet` → `teto-sweet`, `low-key` → `teto-low-key`) |
| `[happy=60,fun=40]` | Mix multiple emotions in one tag (comma-separated, independent `0..100` each) |
| `[speed=115]` / `[speed=85%]` | Override speech speed percentage (`50..200`; alias `spd`) |
| `[pitch=+40]` / `[pitch=-60ct]` | Override pitch shift in cents (`-300..300`; alias `pit`) |
| `[pause=300ms]` / `[pause=0.5s]` / `[pause]` | Insert exact clean silence (`10ms..10s`; bare `[pause]` = `300ms`; aliases `break`, `sil`) |
| `[/]` or `[/happy]` | Pop the previous scoped tag state (falls back to utterance baseline) |
| `[normal]` / `[neutral]` | Switch to unblended neutral style (ignores utterance `-e`) |
| `[reset]` | Clear tag stack and restore utterance baseline (`-e`, `--speed`, `--pitch`) |
| `\[happy\]` | Escape literal square brackets |

### Multi-Parameter Tags & Rules

- Separate multiple parameters in one tag with **commas** `,` (both `=` and `:` are accepted):
  ```text
  [pause=300ms,angry=90,speed=115,pitch=+40]
  [sweet=80%,whisper=80%,speed=90%]
  [reset,speed=110]
  ```
- When `pause` is combined with emotion/prosody in the same tag (in any order), the **silence is inserted first**, then the new style applies to following text.
- One multi-parameter tag pushes **one** entry onto the scope stack, so a single `[/]` restores all values modified by that tag.
- **Safe passthrough**: if any token inside `[...]` is unknown or invalid (e.g. `[1]`, `[注]`, `[foo=50]`), the entire `[...]` is left untouched as literal text.

### Examples

```text
こんにちは！[happy=90]今日はすごくいい天気ですの！[pause=350ms][angry=90,speed=115]ちょっと、聞いてるんですか！？[pause=300ms][sad=85,speed=88]もう…ひどいですの…

本当は[low-key=90]すごく寂しかった[/]んだよね。
```

Run `voiceweak emotions -n <narrator>` to inspect the exact emotion keys for an installed voicebank (e.g. `邪神ちゃん`: `normal, angry, enraged, fun, happy, sad`; `重音テト`: `neutral, teto-overactive, teto-low-key, teto-whisper, teto-powerful, teto-sweet`).

## OpenAI-Compatible HTTP API

```bash
voiceweak serve --addr 127.0.0.1:8080 --api-key YOUR_KEY
```

Endpoints: `POST /v1/audio/speech`, `GET /v1/models`, `GET /v1/audio/voices`, `GET /health`.

```bash
curl -s http://127.0.0.1:8080/v1/audio/speech \
  -H "Content-Type: application/json" \
  -d '{
    "model": "tts-1",
    "voice": "Jashinchan",
    "input": "[happy=80]こんにちは！[pause=250ms][sad=70]もう行っちゃうの？",
    "response_format": "wav"
  }' -o speech.wav
```

Optional request extensions: `"emotion"` (utterance baseline), `"pitch"` (`-300..300` cents), `"inline_tags"` (bool, default `true`), `"en_katakana"` (bool), `"ru_katakana"` (bool), `"zh_approx"` (bool).

## Config & Portable Mode

Run `voiceweak config init` to create `config.json` and a starter `user_dict.csv` (`surface,katakana_reading[,accent[,pos]]`). Placing `config.json`, `voices/`, or `dic/` next to the `voiceweak` binary (or setting `$VOICEWEAK_HOME`) enables portable mode.

## Cross-Compilation

```bash
CGO_ENABLED=0 go build -o voiceweak ./cmd/voiceweak
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o voiceweak.exe ./cmd/voiceweak
CGO_ENABLED=0 GOOS=darwin GOARCH=arm64 go build -o voiceweak-darwin ./cmd/voiceweak
```
