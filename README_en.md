<p align="center">
  <img src="resources/app.png" alt="Snapover" width="96" height="96" />
</p>

<h1 align="center">Snapover</h1>

<p align="center">
  <strong>Copy on Mac with <code>⌘C</code>. Paste on Windows with <code>Ctrl+V</code>.</strong><br>
  Text, screenshots, files, even whole folders.<br>
  Direct over your local network · No account · Free and open source
</p>

<!-- Two-machine demo (screen recording GIF or MP4) goes here; use the screenshot until it exists. -->

<p align="center">
  <img src="docs/images/showcase.png" alt="Snapover main window and quick paste" width="900" />
</p>

<p align="center">
  <a href="https://github.com/2fa0/snapover/releases/latest"><strong>Download for macOS</strong></a>&nbsp;&nbsp;&nbsp;&nbsp;<a href="https://github.com/2fa0/snapover/releases/latest"><strong>Download for Windows</strong></a>
</p>

<p align="center">
  <a href="https://2fa0.github.io/snapover/"><img src="https://img.shields.io/badge/website-2fa0.github.io-2ea44f?style=flat-square" alt="Website" /></a>
  <a href="https://github.com/2fa0/snapover/releases"><img src="https://img.shields.io/github/v/release/2fa0/snapover?style=flat-square&color=blue" alt="Release" /></a>
  <img src="https://img.shields.io/badge/macOS%2013%2B-000000?style=flat-square&logo=apple" alt="macOS 13+" />
  <img src="https://img.shields.io/badge/Windows%2010%2F11-0078D4?style=flat-square&logo=windows" alt="Windows 10/11" />
  <img src="https://img.shields.io/badge/Go-1.27+-00ADD8.svg?style=flat-square&logo=go" alt="Go 1.27+" />
  <img src="https://img.shields.io/badge/license-Apache--2.0-green.svg?style=flat-square" alt="Apache-2.0 License" />
</p>

<p align="center">
  <strong>English</strong> | <a href="README.md">简体中文</a>
</p>

---

## Why Snapover

Apple's Universal Clipboard only works between Apple devices. Once a Mac and a Windows PC sit on the same desk, copying on one and pasting on the other is something the OS will not do for you.

So every day turns into tiny detours: opening a chat app to message yourself a link, saving a screenshot just to send it over and dig through Downloads, or reaching for a USB stick and waiting on a cloud folder. Every extra step breaks the task you were actually doing.

Snapover removes the middle steps. Put both computers on the same local network, pair them once, and go back to the habit you already have: copy here, paste there. No relay app to open, no file names to track, and no window to keep around.

## What it looks like in practice

- **Move files and whole folders across computers**: select a few files or an entire folder in Finder on Mac and press `⌘C`, switch to Windows Explorer and press `Ctrl+V`. The directory structure and files land intact — no zipping, uploading, or downloading.
- **Paste screenshots straight into the other computer**: take a screenshot on Windows, switch back to Mac, and press `⌘V` right into your document or chat instead of saving, sending, and cleaning up Downloads later.
- **Carry links, text, and snippets without thinking**: copy a verification code, a link, or a table snippet while working on one screen and paste it on the other — no more using a chat window as your personal scratchpad.

## Install and pair

### 1. Install Snapover on both computers

Download the package from [Releases](https://github.com/2fa0/snapover/releases/latest):

- **macOS 13+**: choose `snapover-<version>-arm64.dmg` for Apple silicon or `snapover-<version>-amd64.dmg` for Intel, then drag Snapover into **Applications**.
- **Windows 10/11 x64**: extract `Snapover-<version>-windows-x64.zip` and run `Snapover.exe`, keeping the accompanying files together. Add an empty `portable.flag` beside it to store data in a local `data/` folder.

<details>
<summary><strong>Hit a security prompt or connection issue? View first-launch notes</strong></summary>

<br>

- **macOS:** builds use a fixed self-signed certificate and are not notarised by Apple. On first launch, right-click `Snapover.app` and choose **Open**, or run `xattr -cr /Applications/Snapover.app`. When upgrading from an earlier ad-hoc build to `0.13.1`, grant **Accessibility** permission once; subsequent updates signed with the same certificate keep it. Allow **Local Network** access when macOS asks.
- **Windows:** builds are not code signed, so SmartScreen may require **More info → Run anyway**. Allow inbound TCP `47821`; automatic discovery also uses UDP `5353`. The **Devices** page can add the firewall rule before pairing.

</details>

### 2. Pair once, reconnect automatically

1. Connect both computers to the same local network. Open **Devices → Add Device** on each one.
2. On **just one computer**, click **Pair** next to the other computer's name. If the list is empty, click **Search Again**, or enter the address shown under **Connect by Address** on the other computer and click **Connect**.
3. Check that both screens show the same **six-digit code**, then confirm on **both** computers.

Once paired, Snapover remembers the other machine and reconnects automatically. Nothing is synced before both sides confirm.

### 3. Copy. Switch computers. Paste.

That is the whole workflow. Snapover stays in the menu bar or system tray; closing its window does not stop synchronization.

For manual sync, network selection, multiple devices and connection troubleshooting, see [features and behaviour](docs/features_en.md).

## Clipboard history

Everything you copy stays in your local history. When you need the item you copied two minutes ago — or a screenshot you forgot where you took — you do not have to switch back and hunt for it again.

- Press `⌥⌘V` (`Alt+V` on Windows) to open quick history, type to search the full text, and press Enter to paste into the app in front of you.
- Pin addresses, templates, or snippets you reuse often; the first nine paste with `⌘1`–`⌘9` (`Ctrl+1`–`Ctrl+9` on Windows).
- Images and long text come with previews. Hover an image row for a larger version, or click **View Larger** to scale and pan it in its own window.
- Entries stay for 1000 items or 30 days with a 2 GB budget, both adjustable in **Settings → History Storage**.

| Action | macOS | Windows |
| --- | --- | --- |
| Open quick history | `⌥⌘V` or `Cmd+Shift+V` | `Alt+V` |
| Copy and sync in manual mode | `⌥⌘C` | `Ctrl+Alt+C` |
| Paste one of the first nine pinned items | `⌘1`–`⌘9` | `Ctrl+1`–`Ctrl+9` |
| Write to the clipboard without pasting | `⌥Enter` | `Alt+Enter` |
| Pin or unpin the selected item | `⌘⇧P` | `Ctrl+Shift+P` |
| Delete the selected item | `⌘⇧⌫` | `Ctrl+Shift+Backspace` |

Every shortcut can be changed in Settings. Quick paste on macOS requires **System Settings → Privacy & Security → Accessibility** permission.

## Privacy and security

- **Direct encrypted connection**: devices talk directly over TLS 1.3 with no server in between. First pairing verifies a six-digit code confirmed on both computers; later connections check the pinned certificate, and unpairing revokes trust and closes the connection immediately.
- **Passwords stay out**: content marked as sensitive by a password manager is neither saved to history nor sent.
- **One-click Privacy Mode**: turn on **Privacy Mode** whenever you are handling sensitive data — local copies are not recorded and nothing is sent or received. Turning it off resumes from the next copy event without replaying what was ignored.
- **Data stays on your machines**: clipboard data, paired-device records and history live locally (`~/Library/Application Support/Snapover` on macOS, `%AppData%\Snapover` on Windows). There is no telemetry and no automatic log upload, and logs never contain clipboard text, image bytes or private keys.
- Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md), rather than disclosing them in public.

## More controls and extras

- **Copy and paste files and folders**: multi-selections and whole folders in Finder or Explorer paste across computers with directory structure and empty folders intact. A batch is capped at 20 MB by default, adjustable under **Settings → Clipboard Sync → Size Limits**.
- **Send large files on purpose**: use Finder Services, Windows "Send to", or the main window to drop files straight into the peer's receiving folder without touching your clipboard. Multi-selection, pause, resume and reconnect all work, with no app-imposed size limit; only regular files are supported, so copy folders through the clipboard instead.
- **Sync on your terms**: automatic or manual sync, pause, text only, exclude applications or switch the list to a whitelist, or ignore just the next copy — each has its own control.
- **Work across networks**: when the two computers are on different networks, connect both to Tailscale and enable it in Snapover for an encrypted peer-to-peer link. Discovery and connection still use physical subnets by default.
- **Standalone mode**: use Snapover purely for local clipboard history and quick paste, with no listening port and no network announcements.
- **LocalSend interop**: turn on **LocalSend Compatibility** under **Settings → Phone & Sharing → LocalSend** to pick a nearby LocalSend device on the **Send File** page; received files go to the receiving folder.
- **Scan to get on phone**: right-click an item in history or Quick Paste and choose **Scan to get on phone**. Only that item is shared. Web Access can stay off. The share ends after five minutes or when the QR window closes. Use only on a trusted LAN.
- **Web access from a phone**: turn on **Web Access** under **Settings → Phone & Sharing → Phone Access** and scan the QR code. Search recent previews, view images and download files or folder ZIPs on Android and iPhone. Send a file to a selected phone, or allow phones to send text, photos and files back. Web access uses plain HTTP. Enable it only on trusted networks.
- **Other preferences**: custom shortcuts, English and Chinese interfaces, launch at login and automatic updates; on Windows, transfers can keep the machine awake.

Limits at a glance:

| Item | Default | Notes |
| --- | --- | --- |
| Text | 1 MB | Adjustable to 1–20 MB in Settings, counted in bytes |
| Images | 20 MB | Images above the limit stay in local history only |
| File batches copied to the clipboard | 20 MB | Adjustable; sending files on purpose is not affected |
| History | 1000 items / 30 days / 2 GB | Unpinned entries go first; pinned entries are never removed automatically |

Known limitations:

- **Remote desktop:** disable clipboard sharing for Windows RDP sessions. `rdpclip.exe` can overwrite content after Snapover receives it.
- **Images:** transport uses PNG, which keeps transparency. Windows also publishes a 24-bit bitmap for applications that accept only that form, and those paste it flattened.
- **Not built in:** internet discovery and relaying, and rich-text sync.

<details>
<summary><strong>How does it compare to Maccy, Ditto, or LocalSend?</strong></summary>

<br>

Snapover overlaps with a few great, focused tools. If one of them is all you need, use it:

| What you mostly need | Better fit |
| :--- | :--- |
| Clipboard history on one Mac | [Maccy](https://maccy.app) |
| Clipboard history on one Windows PC | [Ditto](https://ditto-cp.sourceforge.io) |
| Occasional file transfers between devices | [LocalSend](https://localsend.org) |
| **Two computers on the same desk, moving text, screenshots, files, history, and CLI output both ways** | **Snapover** |

</details>

## Development and build

The interface is built with Go and [MyGo](https://github.com/egoist/mygo) on native OS controls, with no embedded browser and no Electron shell.

The package also ships `snapover-cli`, which reuses the pairing and connection the desktop app already has with no second setup — handy in scripts or when pushing terminal output to the other computer:

```sh
snapover send file './report.pdf' './screenshot.png'
snapover send text 'hello'
snapover send image './screenshot.jpg'
cat ./error.log | snapover send text --stdin
```

Files land in the other computer's receiving folder; text and images go to its clipboard. See the [CLI guide](docs/cli_en.md) for the full reference.

Running from source requires **Go 1.27.3+** (see `go.mod`), with no cgo:

```sh
git clone https://github.com/2fa0/snapover.git
cd snapover
go test ./...
go run ./cmd/snapover
```

Source builds cannot self-update, and system integrations such as Finder Services require a packaged app. Packaging and release instructions are in [docs/build_en.md](docs/build_en.md).

## License and thanks

The native UI, packaging and auto-update plumbing come from [MyGo](https://github.com/egoist/mygo). Thanks to egoist and everyone who has contributed to it.

Snapover is licensed under the [Apache License 2.0](LICENSE), copyright © 2026 2fa0. You may use, modify and distribute it, including commercially, provided you keep the copyright and license notices, ship the license text with every distribution, and follow its patent and trademark terms. Third-party components bundled with it keep their own licenses; see [THIRD_PARTY_NOTICES.txt](resources/THIRD_PARTY_NOTICES.txt) for the full list.

<p align="center">
  Found a bug or have a workflow in mind? <a href="https://github.com/2fa0/snapover/issues">Open an issue</a> — feedback is welcome.
</p>
