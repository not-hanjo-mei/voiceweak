<div align="center">

<img src="assets/logo.png" alt="voiceweak logo" width="340" />

**Standalone, fast, pure-Go offline TTS engine — CLI, OpenAI-compatible HTTP API, TUI, native Material Design 3 GUI, and Android.**

![Go Version](https://img.shields.io/badge/Go-1.27%2B-00ADD8?style=flat-square&logo=go&logoColor=white)
![Platforms](https://img.shields.io/badge/platforms-Linux%20%7C%20macOS%20%7C%20Windows%20%7C%20Android-2F6F4E?style=flat-square)
![SIMD](https://img.shields.io/badge/SIMD-AVX2%2BFMA%20%7C%20ARM64%20NEON-7C4DFF?style=flat-square)
![Desktop](https://img.shields.io/badge/desktop-CGO__ENABLED%3D0-0A7E8C?style=flat-square)
![i18n](https://img.shields.io/badge/i18n-EN%20%7C%20%E7%AE%80%E4%BD%93%E4%B8%AD%E6%96%87%20%7C%20%E7%B9%81%E9%AB%94%E4%B8%AD%E6%96%87%20%7C%20%E6%97%A5%E6%9C%AC%E8%AA%9E-C2185B?style=flat-square)
![License](https://img.shields.io/badge/license-MIT-blue?style=flat-square)

</div>

---

## Overview

One self-contained binary provides **four interfaces**, zero Python/ONNX runtime dependencies, and hand-tuned Plan 9 assembly SIMD kernels for both x86-64 (`AVX2+FMA`) and ARM64 (`NEON` + `SQRDMULH`):

| Interface | Command | Highlights |
| --- | --- | --- |
| **CLI** | `voiceweak say` (`s`) | Scriptable batch/stdin/stdout synthesis, voicebank & dictionary management, JSON listing |
| **HTTP API** | `voiceweak serve` (`srv`) | OpenAI-compatible `POST /v1/audio/speech`, Bearer auth, optional voicebank preloading |
| **TUI** | `voiceweak tui` (`t`) | Charm `bubbletea` terminal studio with full mouse/slider drag support and playback history |
| **Desktop & Android GUI** | `voiceweak gui` (`g`) | Native GPU-rendered Material Design 3 Expressive UI via `mygo/ui` (zero webview), adaptive `<720dp` phone layout, `MediaStore` Downloads export & system share |

### Key Capabilities

- **Zero-dependency desktop binary** (`CGO_ENABLED=0`) on Linux, macOS, and Windows.
- **Single-pass inline expression tags** (`[happy=80]`, `[speed=115]`, `[pitch=+40]`, `[pause=300ms]`, `[/]`) with smooth ~60 ms raised-cosine transitions and intact MeCab accent sandhi.
- **Multilingual approximate G2P** for Japanese voicebanks: English (`--en-kata`), Russian (`--ru-kata`), and full Mandarin Chinese (`--zh-approx`, 41,923 Simplified/Traditional Hanzi + 47k-phrase polyphone disambiguation).
- **Flexible pronunciation overrides**: inline ruby `{surface|reading[|accent]}` and plain-text `user_dict.csv` with both kana and `py:<pinyin>` support.
- **Memory-conscious runtime**: Unix read-only `mmap` for MeCab dictionaries, zero-alloc WaveNet buffer reuse, streaming voicebank loading, bounded in-memory take history (`128 MiB` desktop / `48 MiB` mobile), and 1-voice LRU eviction on mobile.

---

## Screenshots

### Desktop GUI (`voiceweak gui`)

<p align="center">
  <img src="assets/screenshots/desktop-studio-dark.png" alt="Desktop Studio — Dark Theme" width="100%" />
</p>

| Light Mode (Dynamic Avatar Color) | Settings (OKLCH Palettes & 4 Locales) |
| :---: | :---: |
| ![Desktop Studio Light](assets/screenshots/desktop-studio-light.png) | ![Desktop Settings Dark](assets/screenshots/desktop-settings-dark.png) |

### Android / Mobile GUI (`<720dp`)

<table align="center">
  <tr>
    <td align="center"><img src="assets/screenshots/mobile-studio-dark.png" alt="Mobile Studio" width="250" /><br/><sub>Studio</sub></td>
    <td align="center"><img src="assets/screenshots/mobile-api-dark.png" alt="Mobile OpenAI API" width="250" /><br/><sub>OpenAI API</sub></td>
    <td align="center"><img src="assets/screenshots/mobile-settings-dark.png" alt="Mobile Settings" width="250" /><br/><sub>Settings</sub></td>
  </tr>
</table>

### Terminal UI (`voiceweak tui`)

<p align="center">
  <img src="assets/screenshots/tui-studio.png" alt="Terminal UI Studio" width="100%" />
</p>

---

## Quick Start

```bash
# 1. Build standalone desktop binary (pure Go, no CGO)
CGO_ENABLED=0 go build -o voiceweak ./cmd/voiceweak

# 2. Install a voicebank package and MeCab UniDic dictionary (directory or .zip)
./voiceweak install /path/to/voicebank.ovpk
./voiceweak install-dic /path/to/dic          # also accepts voiceweak-dic.zip

# 3. Inspect installed voicebanks and emotion keys
./voiceweak voicebanks
./voiceweak emotions -n "Kasane Teto"

# 4. Synthesize speech
./voiceweak say -n Jashinchan -s "こんにちは！" -o out.wav

./voiceweak say -n "Kasane Teto" \
  -s "[sweet=90]おはよう！[pause=300ms][whisper=90,speed=88]実はね、内緒の話があるんだ…" \
  -o teto.flac

# Pipe text from stdin or write raw audio to stdout
echo "Hello from voiceweak!" | ./voiceweak say -n teto -s - -f mp3 -o hello.mp3

# 5. Launch interactive interfaces or HTTP API
./voiceweak tui
./voiceweak gui
./voiceweak serve --addr 127.0.0.1:8080
```

### Getting a MeCab Dictionary

`voiceweak` requires a compiled UTF-8 MeCab binary dictionary containing `sys.dic`, `unk.dic`, `char.bin`, and either standard `matrix.bin` or SVDS-compressed `matrix.bin.400.usi` + `matrix.bin.400.vhti` (optional companions: `dicrc`, `dic_ja.dic`, `lang_en.txt`). **UniDic** is recommended because it provides pitch-accent sandhi metadata (`aType`/`aConType`/`aModType`).

- **Quickest (`unidic-lite`, compact UniDic 2.1.2):**
  ```bash
  pip install unidic-lite
  DIC=$(python3 -c "import unidic_lite; print(unidic_lite.DICDIR)")
  ./voiceweak install-dic "$DIC"
  ```
- **Full NINJAL UniDic (2.1–3.1):** download a compiled binary archive (e.g. `unidic-mecab-2.1.2_bin.zip`) from the [UniDic downloads page](https://clrd.ninjal.ac.jp/unidic/download.html) and pass the `.zip` directly to `./voiceweak install-dic`, or run:
  ```bash
  pip install unidic && python3 -m unidic download
  ./voiceweak install-dic "$(python3 -c 'import unidic; print(unidic.DICDIR)')"
  ```
- **Linux package fallback (`IPADIC`, no pitch-accent sandhi columns):**
  ```bash
  sudo apt install mecab-ipadic-utf8
  ./voiceweak install-dic /var/lib/mecab/dic/ipadic-utf8
  ```
- **Android import:** package the dictionary files into a single `.zip` (at the archive root or inside `dic/`) and import it from the **Voices** tab:
  ```bash
  zip -j voiceweak-dic.zip "$DIC"/{sys.dic,unk.dic,char.bin,matrix.bin,dicrc}
  ```

### CLI Subcommands

| Command | Aliases | Purpose |
| --- | --- | --- |
| `voiceweak say [flags] [text]` | `s` | Synthesize speech to file or stdout (`-o -`) |
| `voiceweak voicebanks [flags]` | `ls`, `vb` | List discovered voicebanks, aliases, and emotions (`--json`) |
| `voiceweak emotions -n <name>` | `emo`, `e` | Print emotion keys for a voicebank (`--json`) |
| `voiceweak install <file>` | `i` | Copy a voicebank archive into `voices_dir` |
| `voiceweak install-dic <dir\|zip>` | — | Import MeCab UniDic files (SVDS or standard `matrix.bin`) |
| `voiceweak config [init]` | `cfg` | Show active paths/settings, or scaffold `config.json` & `user_dict.csv` |
| `voiceweak serve [flags]` | `srv` | Run the OpenAI-compatible HTTP server |
| `voiceweak tui [flags]` | `t` | Launch the terminal UI |
| `voiceweak gui [flags]` | `g` | Launch the native Material Design 3 GUI |

---

## Audio Formats

| Format | Desktop (no `ffmpeg`) | Desktop (with `ffmpeg`) | Android APK |
| --- | --- | --- | --- |
| **WAV** | Built-in (pure Go) | Built-in | Built-in |
| **FLAC** | Built-in (pure Go) | Built-in | Built-in |
| **PCM** | Built-in (16-bit LE) | Built-in | Built-in |
| **MP3** | Built-in (`shine-mp3`) | `ffmpeg` (`libmp3lame`) | Built-in (`shine-mp3`) |
| **AAC** | — | `ffmpeg` | Built-in (`MediaCodec` ADTS, API 26+) |
| **OPUS / OGG** | — | `ffmpeg` | Built-in (`MediaCodec` + Ogg muxer, API 29+) |

---

## Inline Tags (Emotion, Prosody & Pause)

Inline tags work across **CLI, TUI, GUI, and `/v1/audio/speech`** by default (disable with `--tags=false`, `"inline_tags": false` in `config.json`, or `"inline_tags": false` in the API request).

Emotions and prosody are applied per-phone and per-frame in a **single synthesis pass** so MeCab preserves full-sentence context and accent sandhi without splicing separate audio clips.

| Tag | Description |
| --- | --- |
| `[happy]` | Set emotion to **100%** (omitted value defaults to `100`) |
| `[happy=80]` / `[happy=80%]` | Emotion mix percentage (`0..100`, optional `%`) |
| `[sweet=80]` | Prefix-stripped shorthand when unambiguous (e.g. `sweet` → `teto-sweet`, `low-key` → `teto-low-key`) |
| `[happy=60,fun=40]` | Mix multiple emotions in one tag (independent `0..100` each) |
| `[speed=115]` / `[speed=85%]` | Speech speed percentage (`50..200`; alias `spd`) |
| `[pitch=+40]` / `[pitch=-60ct]` | Pitch shift in cents (`-300..300`; alias `pit`) |
| `[pause=300ms]` / `[pause=0.5s]` / `[pause]` | Insert exact silence (`10ms..10s`; bare `[pause]` = `300ms`; aliases `break`, `sil`) |
| `[/]` or `[/happy]` | Pop the previous tag scope (restores utterance baseline) |
| `[normal]` / `[neutral]` | Switch to unblended neutral style (ignores `-e`) |
| `[reset]` | Clear tag stack and restore utterance baseline (`-e`, `--speed`, `--pitch`) |
| `\[happy\]` | Escape literal square brackets |

**Rules:**
- Separate parameters with commas `,` (both `=` and `:` work): `[pause=300ms,angry=90,speed=115,pitch=+40]`.
- When `pause` is combined with emotion/prosody, **silence is inserted first**, then the new style applies to following text.
- One multi-parameter tag pushes a **single** scope frame, so one `[/]` reverts all of its parameters.
- **Safe passthrough**: unknown or malformed brackets (e.g. `[1]`, `[注]`, `[foo=50]`) stay literal text.

```text
こんにちは！[happy=90]今日はすごくいい天気ですの！[pause=350ms][angry=90,speed=115]ちょっと、聞いてるんですか！？[pause=300ms][sad=85,speed=88]もう…ひどいですの…

本当は[low-key=90]すごく寂しかった[/]んだよね。
```

---

## Multilingual G2P, Polyphones & Pronunciation Overrides

Japanese voicebanks can speak mixed foreign text directly:

- **English** (`--en-kata`, default `true`): dictionary + compound splitting + acronym spelling → katakana.
- **Russian** (`--ru-kata`, default `true`): Cyrillic phonological G2P → katakana.
- **Mandarin Chinese** (`--zh-approx`, opt-in):
  - Full **41,923-character** Simplified/Traditional/extension Hanzi coverage via `go-pinyin` (preserves `ü` vs `u`, e.g. `绿` ≠ `路`, `女` ≠ `努`).
  - Embedded **29 KB** losslessly pruned polyphone phrase table (`2,825` entries reproducing all `47,154` curated phrases from `phrase-pinyin-data` v0.20.1, e.g. `重庆`, `厦门`, `银行行长`, `音乐/快乐`, `着火/看着`, `校对/学校`, `角色/角落`).
  - Converts Arabic `0` (integers, leading zeros, and decimals like `1.0`) to `零` in ZH mode.

### Inline Ruby Overrides `{surface|reading[|accent]}`

Override any word on the fly — works alongside emotion tags and beats `user_dict.csv`:

```text
{重音|カサネ}Teto reads {重音|zhong yin} as stress, or {重音|chongyin} explicitly.
{重音|かさね|LHH}  {西安|xi'an}  {宾馆|binguan}  {旅行|lǜ xíng}  {绿|lu:4}
```

- Accepts **katakana**, **hiragana**, or **Mandarin pinyin** (spaced, concatenated via DP segmentation, tone-numbered `1`–`5`, Unicode tone marks, apostrophes, `ü`/`v`/`u:`, or explicit `py:` prefix).
- Optional third field sets accent nucleus (`0`, `4`) or explicit mora pattern (`LHH`, `LHHHH`).
- Escape literal braces with `\{` and `\}`. Non-reading braces like `{foo}` or `{a|123}` pass through untouched.

### Custom Dictionary (`user_dict.csv`)

UTF-8 CSV edited directly or inside the GUI **Dict** tab (longest match wins; ASCII letters match case-insensitively on word boundaries):

```csv
# Format: surface,reading[,accent[,pos]]
重音テト,カサネテト,LHHHH,名詞
重音Teto,py:chong yin te tuo,0,名詞
voiceweak,ボイスウィーク,4,名詞
```

> Precedence order: **Inline `{surface|reading}`** → **`user_dict.csv`** → **Polyphone phrase table** → **Single-char / MeCab G2P**.

---

## OpenAI-Compatible HTTP API

```bash
voiceweak serve --addr 127.0.0.1:8080 --api-key YOUR_KEY --preload
```

Endpoints: `POST /v1/audio/speech` · `GET /v1/models` · `GET /v1/audio/voices` · `GET /health`

```bash
curl -s http://127.0.0.1:8080/v1/audio/speech \
  -H "Authorization: Bearer YOUR_KEY" \
  -H "Content-Type: application/json" \
  -d '{
    "model": "tts-1",
    "voice": "Jashinchan",
    "input": "[happy=80]こんにちは！[pause=250ms][sad=70]もう行っちゃうの？",
    "response_format": "wav"
  }' -o speech.wav
```

Optional JSON extensions beyond the standard OpenAI schema:

| Field | Type | Description |
| --- | --- | --- |
| `emotion` | `string` | Utterance baseline emotion expression (e.g. `"happy=60,fun=30"`) |
| `pitch` | `int` | Pitch shift in cents (`-300..300`) |
| `inline_tags` | `bool` | Enable `[emotion/speed/pitch/pause]` parsing (default `true`) |
| `en_katakana` | `bool` | English → katakana G2P |
| `ru_katakana` | `bool` | Russian → katakana G2P |
| `zh_approx` | `bool` | Mandarin Chinese → katakana G2P |

---

## Configuration & Portable Mode

Run `voiceweak config init` to generate `config.json` and a starter `user_dict.csv`.

- **Portable mode**: place `config.json`, `voices/`, or `dic/` next to the binary, or set `$VOICEWEAK_HOME`.
- **Environment variables**: `$VOICEWEAK_VOICES`, `$VOICEWEAK_DIC`, `$VOICEWEAK_USER_DIC`, `$VOICEWEAK_STORAGE`, `$VOICEWEAK_LANG`, `$VOICEWEAK_API_KEY`.
- **In-memory take budgets**:
  - Desktop GUI: max **20 takes** / **128 MiB** PCM
  - Mobile GUI: max **10 takes** / **48 MiB** PCM (and max 1 cached voicebank in RAM)
  - TUI: max **16 takes** / **128 MiB** PCM
  - CLI & API: stateless (audio released immediately after writing)

---

## Building & Cross-Compilation

### Desktop (pure Go, no CGO)

```bash
CGO_ENABLED=0 go build -o voiceweak ./cmd/voiceweak
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o voiceweak.exe ./cmd/voiceweak
CGO_ENABLED=0 GOOS=darwin  GOARCH=arm64 go build -o voiceweak-darwin ./cmd/voiceweak
```

### Android (`arm64-v8a` APK & AAB)

Requires Android SDK + NDK and a **JDK 17** toolchain (`javac` required for Kotlin `jvmToolchain(17)`):

```bash
JAVA_HOME=/path/to/jdk-17 \
  go run github.com/egoist/mygo/cmd/mygo@v0.10.0 build -platform android/arm64

# Verify 16 KB page alignment & APK signature
zipalign -c -P 16 4 dist/android/voiceweak-0.1.0.apk
apksigner verify dist/android/voiceweak-0.1.0.apk

# Install via ADB
adb install -r dist/android/voiceweak-0.1.0.apk
```

The Android build (`mygo.json`) skips embedding the desktop 5 MB `GoogleSans.ttf` font and bundles [DownloadsPlugin.kt](internal/gui/android/DownloadsPlugin.kt) for zero-permission `Download/voiceweak/` export (`MediaStore.Downloads`, Android 10+) and native `MediaCodec` AAC/OPUS encoding.

---

## Project Layout

```text
cmd/voiceweak/          CLI entrypoint & subcommand routing
core/                   TTS engine, SIMD matmul (.s), WaveNet/NHV, MeCab mmap,
                        inline tags, EN/RU/ZH G2P, audio encoders, HTTP API
internal/gui/           Native MD3 Expressive GUI + Android Kotlin plugin
internal/gui/md3/       OKLCH color system & touch-safe MD3 components
internal/tui/           Charm bubbletea terminal UI
internal/i18n/          English, Simplified/Traditional Chinese, and Japanese catalogs
assets/                 App icon, README wordmark logo, screenshots, and Android adaptive icon foreground
mygo.json               Android app packaging manifest
```

## Acknowledgements

`voiceweak` would not be possible without the following open-source libraries, datasets, tools, and research:

### Open-Source Libraries & Dependencies

| Project | Author / Org | Role in `voiceweak` | License |
| --- | --- | --- | --- |
| [`mygo`](https://github.com/egoist/mygo) | EGOIST & MyGo contributors | Native GPU-rendered UI, cross-platform audio playback, and Android packaging runtime | MIT |
| [`bubbletea`](https://github.com/charmbracelet/bubbletea), [`bubbles`](https://github.com/charmbracelet/bubbles), [`lipgloss`](https://github.com/charmbracelet/lipgloss) | Charmbracelet | Interactive terminal UI framework, input widgets, and layout styling | MIT |
| [`termenv`](https://github.com/muesli/termenv) | Christian Muehlhaeuser | Terminal color profile detection and styling | MIT |
| [`go-pinyin`](https://github.com/mozillazg/go-pinyin) | mozillazg | 41,923-character Simplified & Traditional CJK Hanzi pinyin table | MIT |
| [`phrase-pinyin-data`](https://github.com/mozillazg/phrase-pinyin-data) (v0.20.1) | mozillazg | Curated 47,154-phrase Mandarin corpus pruned into `core/zh_phrases.txt.gz` | MIT |
| [`shine-mp3`](https://github.com/braheezy/shine-mp3) | braheezy | Pure-Go fixed-point MP3 encoder fallback (port of [`toots/shine`](https://github.com/toots/shine) by Savonet / Romain Beauxis, originally by Gabriel Bouvigne) | LGPL-2.0 |
| [`purego`](https://github.com/ebitengine/purego) | Ebitengine | CGO-free dynamic library calls (via `mygo`) | Apache-2.0 |
| [`go-text/typesetting`](https://github.com/go-text/typesetting) | go-text contributors | Text shaping and glyph layout (via `mygo`) | Unlicense / BSD-3-Clause |
| [`golang.org/x/*`](https://pkg.go.dev/golang.org/x) | The Go Authors | CPU feature detection (`x/sys`), image decoding (`x/image`), text & networking utilities | BSD-3-Clause |

### Fonts, Tools & Standards

- **[Google Sans](https://github.com/googlefonts/googlesans)** — Desktop GUI typography (`internal/gui/fonts/GoogleSans.ttf`, Copyright © 2025 The Google Sans Project Authors, licensed under the [SIL Open Font License 1.1](internal/gui/fonts/OFL.txt); omitted from Android builds).
- **[MeCab](https://taku910.github.io/mecab/) & Darts** (Taku Kudo) — Japanese morphological analysis dictionary format, double-array trie, and Viterbi lattice model.
- **[UniDic](https://clrd.ninjal.ac.jp/unidic/)** (NINJAL) — Japanese lexicon and accent-phrase sandhi feature conventions.
- **[FFmpeg](https://ffmpeg.org/)**, **LAME**, & **Opus** — Optional external desktop audio encoding backend for highest-quality MP3, AAC, and Ogg Opus output.
- **[Material Design 3](https://m3.material.io/)** & **[Oklab / OKLCH](https://bottosson.github.io/posts/oklab/)** (Björn Ottosson) — Expressive motion principles and perceptual dynamic color system.
- **OpenAI Audio Speech API** — Request/response schema convention for `/v1/audio/speech`.

### Speech Synthesis & DSP Foundations

- **Liljencrants–Fant (LF) model** (Gunnar Fant et al.) — Parametric glottal flow derivative source model.
- **Neural Homomorphic Vocoder (NHV)** & **WaveNet** — Complex-cepstrum LTV harmonic filtering and dilated gated convolutional noise modulation.

> Voicebank packages and MeCab dictionary files are **not** bundled in this repository; users must supply their own lawfully obtained files.

## License

`voiceweak` source code is licensed under the **[MIT License](LICENSE)**.

When distributing compiled binaries, note the bundled third-party components:
- [`github.com/braheezy/shine-mp3`](https://github.com/braheezy/shine-mp3) is statically linked under the **GNU Library General Public License v2.0 (LGPL-2.0)** — users can rebuild/relink with a modified copy directly via `go build`.
- `core/zh_phrases.txt.gz` is derived from [`mozillazg/phrase-pinyin-data`](https://github.com/mozillazg/phrase-pinyin-data) v0.20.1 (**MIT**, Copyright © 2017 mozillazg).
- Desktop builds embed **Google Sans** (`internal/gui/fonts/GoogleSans.ttf`) under the **[SIL Open Font License 1.1](internal/gui/fonts/OFL.txt)** (excluded from Android builds).
