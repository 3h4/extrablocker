<p align="center"><img src="docs/images/banner.jpg" alt="The Extra Blocker shield with its moon in a starry night sky"></p>

<h1 align="center">Extra Blocker</h1>

<p align="center">Protect your attention from addictive algorithms.</p>

**Website: [3h4.github.io/extrablocker](https://3h4.github.io/extrablocker/)**, with the install
line and the documentation in 9 languages.

Extra Blocker blocks websites for the whole computer on a schedule, through its own DNS
resolver, and on a Mac it can stop apps too. It runs beside Cold Turkey Blocker and
reaches what Cold Turkey does not, such as the browsers built into other apps. It has
two goals, equally important: stop the scrolling at night, and do not break the
computer during the working day.

<p align="center"><img src="docs/images/app/en-schedule.png" width="1080" alt="Night blocks sites every day from 22:00 to 06:00"></p>

One Go core, its own DNS resolver, a root service, a command for the terminal, a
desktop app (Wails), installers and the DNS protection, for macOS, Windows and Linux.

| Part | Where |
|---|---|
| Core: rules, schedules, padlock rules, Cold Turkey import, text format | `core/` |
| The resolver | `resolver/` |
| Pointing system DNS at it and back | `sysdns/` |
| Writing a file whole or not at all | `files/` |
| The root service `extrablockerd` | `cmd/extrablockerd/`, `service/` |
| Installing and uninstalling | `install/`, `install.sh`, `install.ps1`, `packaging/` |
| Updating | `update/`, `version/` |
| The command `extrablocker` with a terminal menu | `cmd/extrablocker/` |
| The desktop app (Wails) | `app/` |
| DNS protection plans: browser policy and firewall | `protect/` |
| Everything together, with the real programs and dig | `e2e/` |

The core, the resolver, the service and the command use only Go's standard library.
The desktop app uses Wails v2.

## Build

Go is installed in `~/.local/go` (the official archive from go.dev), and go-winres
in `~/go/bin` (it puts the icon and manifest into the Windows app).

```bash
./build.sh
```

Runs every test, builds `extrablocker` and `extrablockerd` for macOS, Linux and Windows,
the desktop app for macOS (one file for Apple Silicon and Intel) and for Windows, and
the packages to hand out. It installs nothing. The apps are put in `dist/apps.noindex`,
which Spotlight skips, so a search finds Extra Blocker only where it is installed. For the
same reason the app in the Windows package is `extrablocker-app.bin` until it is
installed. On Linux it is the menu entry the installer writes that makes it show.

| Package | For | How it installs |
|---|---|---|
| `dist/release/ExtraBlocker-0.1.0-macos.pkg` | macOS 12 and later | double click, the administrator once |
| `dist/release/ExtraBlocker-0.1.0-windows-amd64.zip` | Windows 10 and 11 | unpack, double click `Install.cmd` |
| `dist/release/ExtraBlocker-0.1.0-linux.deb` | Ubuntu 24.04, Debian 13, Mint 22 and later | double click, the administrator once |
| `dist/release/ExtraBlocker-0.1.0-linux.rpm` | Fedora | double click, the administrator once |
| `dist/release/ExtraBlocker-0.1.0-linux-amd64.tar.gz` and `-arm64` | Linux with systemd and nftables, desktops and servers | unpack, `sh install.sh` |

`dist/release/SHA256SUMS` covers the packages. All of them run the same
`extrablocker install`, which shows its plan and changes nothing until it is told to.
The macOS package puts the programs in the service folder and its postinstall script
runs `extrablocker install --yes` from there. Nothing is signed with a developer
certificate yet, so macOS and Windows warn about a downloaded copy.

The Linux desktop app is built on Linux, in containers, with Podman and no administrator:

```bash
EXTRABLOCKER_LINUX=user@computer ./build.sh
```

That sends the source to an Intel or AMD computer over ssh, runs
`packaging/linux/build-app.sh` there, for both processors, and fetches the result.
Without the variable there is no `.deb` or `.rpm`, and the archives carry only the command
(with its menu) and the service, so set it for a release. The app is built on Ubuntu 24.04 and uses the
system's own WebKitGTK 4.1. Where that is missing, as on a server, the installer
leaves the app out, says which package it needs and locks the padlock at once.

The `.deb` and `.rpm` packages (`packaging/linux/build-packages.sh`) are for
both processors. They carry a release folder for each in `/usr/lib/extrablocker`, and
their scripts choose the right one and refuse other processors. They bring WebKitGTK
with them. The scripts run
`extrablocker install --yes` from there, and `extrablocker uninstall --yes` when the
package is removed, which an administrator can do even while the padlock is locked, as
with the command. An update or a new installation keeps the lists and the padlock. After
uninstalling from the app or with the command, the package is still listed as installed
until it is removed too. The packages are not signed, so Fedora mentions that it skipped
the check.

## Try it without installing

The command has a development mode, a copy of your lists where nothing is blocked.
The app normally shows the install command when the service is absent. Set
`EXTRABLOCKER_POLICY` to a disposable policy JSON file to preview the app in
development mode. Changes are saved to that file and have no effect on DNS.

```bash
dist/extrablocker demo
dist/extrablocker
```

Where the service is installed the command always goes to it, never to the copy, since a
block added to the copy would block nothing. If the service does not answer, because it is
starting or stopped, the command says so and how to start it.

On a Mac, `./dev.sh` opens the built app in development mode, with the default list. It
starts over every time, so nothing changed there is kept.

The service in dev mode, as yourself: the policy, the unlock file and the socket live
in one folder, the resolver answers on 127.0.0.1:5354 and the system's DNS is never
touched.

```bash
dist/extrablockerd run --dev /tmp/eb-dev
```

```bash
EXTRABLOCKER_SOCKET=/tmp/eb-dev/extrablocker.sock EXTRABLOCKER_DEV_DIR=/tmp/eb-dev dist/extrablocker status
```

```bash
dig @127.0.0.1 -p 5354 youtube.com
```

The same two variables point the app at the dev service. Leave `EXTRABLOCKER_POLICY`
unset because it selects the file store instead. The development service runs a real
resolver on the chosen port. The app shows Development mode in the sidebar and the
address under DNS protection. Only queries sent to that port use its rules.

On a Mac the shield in the menu bar, and on Linux the one in the panel, opens the desktop
window or creates a list. Each time the menu opens it groups ordinary lists by
the actual clock and pauses, even when the editor simulates another time.
Choose a list to open it or use Add website to focus its block field. The same
domain rules apply. Adding a domain leaves the schedule and any pause intact.
Closing the window keeps the shield available, and so does Quit Extra Blocker
(Cmd+Q) in the app menu or the Dock: it only closes the window. While the window is
closed the app is in neither the Dock nor the app switcher. The shield's menu
has no Quit, only Uninstall, which is grey while the padlock is locked. To quit while
developing, use the Development mode box at the bottom of the sidebar. Logging out,
restarting or shutting down the Mac ends the app, and so does Force Quit. The service
keeps running. At login the installed app opens by itself with only the shield
(`/Library/LaunchAgents/se.extrablocker.app.plist`, `--background`, and on Linux
`/etc/xdg/autostart/extrablocker.desktop`).

On Linux the shield is a StatusNotifierItem (`app/status_linux.go`), which Ubuntu, KDE and
most other desktops show. A plain GNOME, as on Fedora, shows none without the AppIndicator
extension. The app then ends with its window, and a login start without a panel ends by
itself after a minute. The blocking is in the service and goes on either way. Opening the
app once more shows the window of the one that is open already. The window has no menu of
its own there, since Wails loses what the items do when a menu is updated. The two layouts,
the updates and Uninstall are in the shield's menu.

With
`EXTRABLOCKER_PREVIEW=127.0.0.1:34115` the app serves its interface to a browser
instead of opening a window, with the same Go methods behind it (loopback only, and
every call needs a token only the served page has). `EXTRABLOCKER_FRONTEND=app/frontend`
serves the interface from disk while editing it.

## Reading the schedule

Select a day on the overview to see its scheduled intervals in time order. Select
an interval to open the corresponding list's schedule. Inspecting a day leaves the
clock and policy unchanged. The chart shows scheduled times even for paused lists.

A website lookup checks the policy locally. It also shows the next change within
the coming week, accounting for overlapping lists, exceptions and pauses. This
forecast is hidden while a simulated clock is selected.

While browsing a list, use Command F on Mac or Control F on other systems to
focus the block search. Add Shift for exceptions. Show more loads the next batch
of rules. In the schedule editor, Escape cancels a drag. When leaving an edited
schedule or configuration page, Cancel keeps the draft open.

## The resolver

`resolver/` is a small DNS server. A name an active list blocks gets "no such name"
(NXDOMAIN, never cached), everything else is passed on unchanged:

- the health name `extrablocker-health.invalid` answers 127.0.0.1, which tells the
  resolver from any other DNS server
- one-label names and reverse lookups of private addresses are not sent out
- names in a network zone go to the network's own DNS when the policy allows it, for
  printers and other names only the local network knows. None are built in.
  `config.json` names them for one computer (`"resolver": {"networkZones":
  ["office.example.se"]}`), and a reinstall keeps them
- upstream is Cloudflare. If several upstreams are slow, the next one starts after
  0.4 seconds. If none answers, the network's own DNS is the last resort, so a
  network that only allows its own DNS still works. If that network drops the queries
  to Cloudflare without an answer, a name the computer has not cached takes 0.8 to 1.6
  seconds longer. Blocking is decided before forwarding, so the fallback never opens a
  blocked name.

The policy is compiled once a minute into hash sets. A blocked query takes about
0.3 microseconds. A test compares the compiled decision with the core's on the real
export at every minute where a schedule switches (0 differences).

## The service

`extrablockerd run` owns the policy, answers on a local socket and checks every change
itself. The resolver runs inside it, with the settings in `config.json` in the service
folder. It must answer its health query before the system's DNS is pointed at it, and
every original setting is saved first. Each minute the service points new network
services, follows the network's DHCP servers and empties the system's DNS cache when a
schedule switches. When it stops it gives the DNS back, and nothing is pointed at it
after that. If the resolver cannot listen (port 53 taken), nothing is pointed anywhere
and the app and `status` say why. A system that still points at it from before, as after
a power cut, then gets its DNS back.

A service that ends by itself is started again, by launchd at once but at most every 10
seconds, and by systemd after 2 seconds. The Task Scheduler in Windows cannot be trusted with
that, so there the task runs `extrablockerd keep` (`cmd/extrablockerd/keep.go`). It runs the
service as a program of its own and starts it again after 5 seconds, whatever ended it,
since Windows can also tell it to stop when somebody logs off. When `keep` is ended, as
`extrablocker stop` does, the service ends with it at once. The log, with the trace of a
crash, is `/var/log/extrablockerd.log` on a Mac, the journal on Linux and
`extrablockerd.log` in the service folder on Windows.

The lists are in `policy.json` in the service folder. `policy-copy.json` beside it is the
last policy that could be read, written at every start and every change. If `policy.json` is
damaged or gone, the service blocks with the copy, and the app and `status` say so until
the next change, which keeps the damaged file as `policy.json.unreadable`. Without a copy
nothing is blocked, and that is what they say. To start over without any lists, remove both
files and start the service again.

How the system's DNS is pointed:

- **macOS**: networksetup per network service, with the saved settings in
  `/Library/Application Support/ExtraBlocker/original-dns.json`. A network service that
  is missing when the DNS is given back keeps its settings in `unrestored-dns.json`
  beside it. When it is there again the service takes them from there, and so does
  `extrablocker stop`. Neither file is in the service
  folder (`app`), so `uninstall --purge` leaves them. Only the network location in use is
  pointed and given back. If another one still points at Extra Blocker, choose it and run
  `sudo extrablocker stop`.
- **Linux**: nftables sends every DNS packet from accounts other than root to the
  resolver. Nothing in systemd-resolved, NetworkManager or resolv.conf is edited, so
  undoing is deleting the tables, both called `extrablocker_dns`: one for IPv4, and one for
  IPv6 where the computer has it. The status looks at both. One that another program
  removes is back within a minute.
- **Windows**: the DNS servers of each connected adapter, saved first, through
  PowerShell. The service runs as a scheduled task as SYSTEM at start, also on battery and
  without a time limit. Without a network no adapter is connected and there is nothing to
  point, so `status` says 0 of 0 and that it protects.

## Install

```bash
sh dist/install.sh --plan
```

Shows exactly what would happen and changes nothing. Without `--plan` it asks for an
administrator (sudo) and then asks once more before doing anything. On an account
that is not an administrator: `su <admin> -c 'sudo sh dist/install.sh'`.

The script checks both programs against `SHA256SUMS` and refuses a download without
it, then runs `extrablocker install`. With no programs beside it, or when it comes
through a pipe, it fetches the latest release from GitHub instead (`EXTRABLOCKER_URL`
points it somewhere else). The website shows this line with the language of its page
at the end, here German:

```bash
curl -fsSL https://raw.githubusercontent.com/3h4/extrablocker/main/install.sh | sh -s -- --lang de
```

The script speaks the language `--lang` names, otherwise `EXTRABLOCKER_LANG`, otherwise
the computer's, otherwise English, and passes it on to `extrablocker install`. Without
`-s -- --lang de` the line works as before.

It fetches `SHA256SUMS` first and then the package for the computer, which must match
it. On a Mac that is the installer package, run with `installer` after one question
(`--plan` stops after the check). An account that is not an administrator is asked for
an administrator's name and then the password, which are checked before anything is
fetched, and `osascript` runs `installer` as root with them. The password only passes
through pipes, never a file or a command line. The recovery command it shows, once
it is installed, is the one that account can run. A file fetched with curl is not marked as downloaded, so macOS
does not stop the unsigned package. On Linux the archive is unpacked and installed as
from a folder. On Windows, `install.ps1` does the same with the zip, also as
`irm https://raw.githubusercontent.com/3h4/extrablocker/main/install.ps1 | iex`, and
with a language the way the website shows it:
`iex "& { $(irm https://raw.githubusercontent.com/3h4/extrablocker/main/install.ps1) } -Lang de"`.
There the installation gets a window of its own, as an administrator. It stays open until
enter, also after an error (`extrablocker install --pause`).

The macOS package and the Windows folder run the same thing. `extrablocker install` on a Mac:

1. refuses if `/usr/local/bin` could be changed by anyone but an administrator
2. copies `extrablocker` and `extrablockerd` there, and the app to `/Applications`
3. writes `config.json` (keeping the network zones of an earlier one) and a policy if
   there is none: the Cold Turkey export `--seed <file.ctbbl>` names, otherwise the list
   "Addictive sites" (`core.DefaultList`), shown by its name in each language until
   someone renames it, as the policy keeps the English one: the big video and social
   feeds, blocked all week except Sunday 15:00 to 17:00
4. writes the job that opens the app in the menu bar at login, and the launchd job
   `se.extrablocker.appd`, stops an older one and waits until
   launchd has let go of it, starts the job and waits for it to answer
5. writes the profile that turns off secure DNS in the browsers, which the person must
   approve (macOS allows nothing else without MDM)
6. opens the app for the person at the screen. It shows what is left in a wizard, once:
   the browser profile, the firewall and then a separate administrator. The file
   `installation` in the service folder tells one installation from the next, since what
   the window remembers outlives an uninstallation. Installing over an earlier one leaves it.
   The window is then only the wizard, in one size that the person cannot change
   (`app/window.go`), with the buttons in the same places on every step. It stays hidden until
   that is decided. The main window comes when the wizard is done or skipped with Not now.
   After that it is started by hand under DNS protection, Set up. Without the app the profile is
   opened instead. `--no-open` opens neither. An app that is open already is the version
   before, so it is quit first. An update leaves it open, since the app starts itself again

After the install line it is `install.sh` that opens the app, in the language of the
line, on a Mac and on Linux, but not over SSH or as root. The package knows that from `COMMAND_LINE_INSTALL`,
which `installer` sets. A language the person has chosen in the app stays.

On Windows the desktop app is `Extra Blocker.exe` and the command is `extrablocker.exe`.
The installer adds the app to the Start menu and sets the browser and Windows
DoH policy in the registry. On Linux it writes policy files for Chrome, Chromium,
Edge, Brave and Firefox, and leaves a policy file that is already there alone.
`--no-browser-policy` skips the browsers.

`--root <folder>` carries the whole installation out inside a folder, without running a single command,
for review. `sudo extrablocker uninstall` gives the DNS back, quits every
Extra Blocker app that is open, also one in development mode, and removes the firewall and the programs
(the policy stays unless `--purge`). On Linux the folders made for the firewall and for the
browsers' policy files go too, unless something else is in them.

## Updates

The app looks for a newer version once a day (Check for updates in the menus can turn that
off): it reads `SHA256SUMS` of the latest release on GitHub, whose file names hold the
version. When there is one, a card at the foot of the sidebar offers it. Update asks the
service, which is root already, so nobody types a password, and an everyday account can do
it too. That is why nothing about it can be chosen from outside (`update/`): the service
has the address in its code, installs only a version newer than its own, and only a
package that matches `SHA256SUMS`. The packages are not signed, so whoever can publish on
the GitHub account can reach every computer that updates.

The service cannot replace itself while it runs. It prepares everything in `update` in the
service folder, which only root can read, and starts a job of its own:
`se.extrablocker.update` in launchd, `extrablocker-update` with systemd-run, or the task
`ExtraBlockerUpdate`. The job runs a copy of the service from that folder. On Linux it runs
the installed one, since SELinux does not let systemd start a program that lies there. It:

1. copies the installed programs aside,
2. installs the new version with its own installer (on a Mac the package, with
   `installer`), which fails unless the new service answers,
3. if that fails, installs the old programs again the same way,
4. if that fails too, does what `extrablocker stop` does, so the computer has its DNS, and
   leaves the old programs in `update/old`,
5. writes `update/result.json`, which the service reads and the app asks for.

The blocking is off for the seconds the service restarts. On Windows a program that runs is renamed to
`.old` and removed at the next restart. `EXTRABLOCKER_UPDATES` points the check at other
releases in development mode only, where nothing is installed.

The version is in `version/version.go` and nowhere else. An app only finds a version with a
higher number.

Uninstall in the menus is grey while the padlock is locked. Unlocked, it asks, and the
system's dialog asks for an administrator, who runs `extrablocker uninstall`. It is a
threshold and not a protection: an administrator can always run the command.

## Recovery

```bash
sudo extrablocker stop
```

`sudo` refuses an account that is not an administrator. There it goes through one, whose
password both `su` and `sudo` ask for:

```bash
su <admin> -c 'sudo extrablocker stop'
```

Stops the service, gives every network service its DNS back (automatic DNS for any that
still points at Extra Blocker without a record), empties the firewall anchor if there is
one and empties the DNS cache. The DNS works from there on. On a Mac launchd can still
be stopping the service, for up to 30 seconds. The command waits for that and then looks
at the DNS once more, in case the service pointed something at itself at the last moment.
After that it removes the Santa rules and reports what is broken. The apps can be opened again,
since the service is what closes them, and the rules it added in Santa are removed (see
Santa). It needs no network and no working installation. It lasts until the next
restart, or until `sudo extrablocker start`, which the app's **Start again** runs: when
the installed service has not answered for ten seconds the app says it is stopped, and
shows nothing else. `sudo extrablockerd stop` does the same as stop. The report is put
in words only after the DNS is back, in the language of the person who ran sudo.

## The padlock

Free: adding a concrete domain or an app, creating a list, renaming. Needs the
padlock: removing anything, any exception change, any schedule change, deleting a
list, and broad rules (`*` or a whole top-level domain).

In the terminal menu, Schedule… on a list shows its week and adds, changes or removes
one time at a time, written as in the text file (`mon-fri 09:00-17:00`,
`every day 21:30-05:30`).

With the service the padlock is an unlock file that only an administrator can write:
`sudo extrablocker unlock` writes it for 15 minutes, and the app's padlock asks the
system for an administrator to run that same command. A change made with `sudo` and the
command opens it for that change only. The service trusts the file
only when root owns it and nobody else can write it or its folder, and never for
longer than 15 minutes. Anyone may lock again.

The exception is a new installation with the app. The installer then writes the unlock
file without a time limit, so that the person can set up their lists first. The
button says only "Lock", and two arrows (`app/frontend/tour.js`) point at the first list in
the sidebar and then at the padlock, with everything else grey and not clickable. The first lock asks, shows every list with how much it blocks and its times, removes the file, and
from then on every unlock is 15 minutes. Installing again over an existing policy never
opens the padlock, and neither does an installation without the app. Blocking is on
the whole time.

In development mode with a policy file the padlock is simulated, and the dev service
trusts an unlock file owned by the person running it. Nothing is blocked there, so the
app asks for an administrator in its own dialog, which takes any name and password, even
none, and keeps neither. The firewall's Install button asks the same way and installs
nothing.

### A separate administrator

On an account that is an administrator, the person's own password opens the padlock.
The app on a Mac and on Linux has a wizard for that (`app/accounts.go`, `app/frontend/accounts.js`).
This is how it is on a Mac, and what is different on Linux comes after.
It opens once by itself after installation and is then under DNS protection, Set up. Not now
is on the first step only, the others have Back. It has two parts, and every step of the
first and the whole second can be skipped. The last page says what is left:

1. **The ways around the blocking** (`app/frontend/dns.js`): the browser profile and the
   firewall. They come first, since both need an administrator and the person's own
   password is enough until the accounts are changed. They take effect at once. What is on
   already is not asked for again.
2. **The accounts.** The wizard shows every account on this Mac. No account changes before
   the last step, so it can be closed until then.

- **No other administrator:** it is to be created, with the name `itadmin` unless the
  person writes another.
- **There is one already:** the wizard asks whether the person knows its password by
  heart. If so it gets a new one, also when the person's own account is standard already.
  If not, only the person's own account is changed. With several administrators the
  person picks one, and the last step names the others, since they open the padlock too.

The wizard creates a random password to keep out of reach: on paper, with a friend or in a
service that is blocked most of the week. On the last step it must be typed by hand
(pasting is stopped), and only when it is right does this happen, in this order:

1. The administrator is created, or gets the new password, with `sysadminctl
   interactive`, where macOS itself asks for a present administrator.
2. The wizard checks that the account exists, is an administrator, has that password and
   has a secure token if the person's account has one.
3. The person's account is taken out of the `admin` group with `dseditgroup`, run with
   the administrator's name and password. If they do not work, nothing changes. When the
   person has said that they do not know the password, macOS asks for their own instead,
   and the wizard can only check that the other administrator exists and has a token.

If step 3 fails, trying again does not repeat step 1. Afterwards the person can log out at
once, which macOS does as from the Apple menu, so apps with unsaved work may ask first.
Later leaves a reminder on Overview until the next login.

The new password goes to macOS through a pipe or in memory, never through a file, a log or
a command line. The wizard remembers it until it closes. Copy puts it on the clipboard,
which is emptied when the wizard closes if the password is still there.

In development mode and in the browser preview the accounts, the profile and the firewall
are pretend in the wizard and nobody is logged out. The window starts with a copy of this Mac's accounts, which are only read. A
menu before the wizard picks other accounts, another language or the theme, and the
wizard then looks as it does for real. Run the intro guide in the box at the bottom of the sidebar
opens the menu again. Choosing accounts there starts over as after a new installation, however
many times it has run: the padlock is open until the first lock, the arrows come back, the
time is the real one and the window forgets its page, layout and searches. The lists, the
language and the theme stay.

Three things here are up to macOS:

- `sysadminctl` takes the password from the pipe, both for a new account and for a
  new password, and gives a new account its secure token
- the new password also opens FileVault at the next start. Passwords the
  administrator had in Keychain may be locked, which the wizard says
- macOS asks the first time the app logs the person out

Afterwards `sudo` does not work from the person's account. Recovery goes through the
administrator, here with the account name the wizard showed:

```bash
su <admin> -c 'sudo extrablocker stop'
```

**On Linux** the installation has seen to the browsers already, so the first part is only the
firewall. For the accounts, `accounts/` reads and changes them, and `extrablocker account` is the part that
runs as root:

- An administrator is somebody in the group `sudo`, `wheel` or `admin`. The new one is made
  with `useradd` and `chpasswd`, after the system's own dialog (`pkexec`).
- The wizard checks the password for real: `su` becomes that account and `sudo` becomes
  root. The person's account is changed the same way, with the administrator's password.
- The person's account also leaves the groups that give root's rights without asking:
  `lxd`, `incus-admin`, `docker`, `libvirt`, `disk`, `shadow` and `staff`. The last step
  names them before anything is changed.
- If anything goes wrong the account gets all its groups back. So it does if a rule of its
  own in `/etc/sudoers.d` gives it every right anyway. Smaller rules stay, and the last
  page names them, as it does if the root account has a password.
- Afterwards the computer has to be restarted, since programs that are open keep the old
  groups, and a new login does not always end them.
- It needs `sudo`, `su`, `pkexec` and `gpasswd`. Without them the wizard is not offered.

To undo it on Linux, run `usermod -aG sudo <account>` as the administrator, with `wheel` on
Fedora and Arch.

To undo it on a Mac, sign in as the administrator and turn on "Allow this user to administer this
computer" for the account in System Settings, Users & Groups.

## DNS protection

```bash
dist/extrablocker protect plan --write /tmp/extrablocker-plan
```

- **Browser policy** (ready): turns off and locks secure DNS in Chrome, Edge, Brave
  and Firefox, and Windows' own DoH.
- **Firewall**: only the resolver (root) may send DNS out, and the big DoH services are refused on 443 and 853.
  `extrablocker stop` empties it, and `extrablocker start` or installing again loads it with
  the checks below. If they fail it stays off until the next restart or until Install is
  pressed, and the rest of Extra Blocker runs. Install loads one that is off, and replaces
  one that has lost a file, which an upgrade of macOS can take. Ready on a Mac, where
  `sudo extrablocker protect apply --firewall` installs it and loads it at every start. It
  leaves the browser profile alone, so macOS does not ask for that again.
  The app's Install button on DNS protection runs the same command through the
  administrator dialog. It makes the trial's checks first (installed, every network
  service asks Extra Blocker, the resolver answers and reaches the internet, pf has no
  rules of its own) and changes nothing if one fails. With the rules loaded it checks
  DNS again and takes everything away at once if DNS no longer works.
  On Windows it is not ready, and `apply` refuses it.
- **The firewall on Linux** (`protect/install_nft.go`): the same command and the same button
  write the nftables table `inet extrablocker` and the unit `extrablocker-dnslock.service`,
  with the same checks before and after. An account without rights (nobody) asks the system's
  DNS too, since root is let through. The unit is part of `extrablocker.service`: the rules load
  when the service starts and go when it is stopped, so a stopped service never means a
  computer without DNS. DNS that the service has redirected still carries the
  network interface it was meant for when it reaches these rules, so they let addresses on this
  computer through by address and not only by interface. If another program empties every table, as
  `nftables.service` does when it starts, the service redirects DNS again within a minute. The
  app then shows Install at the firewall, which loads its rules again, and so does a restart.

### Trying the firewall

```bash
su <admin> -c 'sudo /usr/local/bin/extrablocker protect try firewall'
```

- **First:** Extra Blocker must be installed and protecting (`extrablocker status`
  says Protecting). The trial refuses otherwise, since a network service that does not
  ask Extra Blocker would lose its DNS.
- **What it does:** it checks without changing anything that the resolver answers,
  that every network service asks it, that a fresh name gets an answer from the
  internet, that ordinary programs get answers and that pf has no rules of its own
  that loading would replace. Then it starts the launchd job
  `se.extrablocker.firewall-try` and only after that loads the plan's anchor. The job
  empties the anchor at the deadline (5 minutes to the next whole minute,
  `--minutes` up to 60) with the system's own tools, also when the terminal is
  closed, and removes itself and the trial's files. With the rules loaded the checks
  run again, and if one fails the anchor is emptied at once. A trial installs nothing
  and does not mark the plan ready.
- **Seeing that it works:** the trial says whether an ordinary program still reaches
  1.1.1.1 on port 53 and 443. By hand, as an ordinary user without sudo, since root
  is let through: `dig example.com` answers, `dig +tcp @1.1.1.1 example.com` and
  `nc -z -G 3 1.1.1.1 443` are refused at once, and web pages open. A plain
  `dig @1.1.1.1 example.com` goes over UDP and waits for its timeout instead.
  `extrablocker protect` says "on trial right now" meanwhile.
- **Ending it:** Enter, Ctrl-C or closing the terminal, or
  `sudo extrablocker protect try end` from another one.
- **Whether the firewall is loaded** only root may read, so the service looks each time it is
  asked (`protect/loaded.go`): the filter is on, the system's rules lead to Extra Blocker's
  and those are there. The app shows a check mark, or that the rules are not loaded and
  Install. After a restart the job `se.extrablocker.pf` loads them again.
- **With DNS completely dead:** `sudo /sbin/pfctl -a se.extrablocker -F all` needs
  nothing but pf, and `sudo extrablocker stop` works too. A restart also clears the
  rules.

## Languages

Everything a person reads speaks 9 languages, with English as the default and as
the fallback text by text: the app, the command, the installer's plan, DNS
protection, the firewall trial, the recovery report, the text file's comments and
errors, the Cold Turkey import, the service's notifications, `install.sh`,
`install.ps1` and the Mac package's pages. English and Swedish are written by hand,
the other 7 by machine. They are English, Swedish, German, Japanese, French, Spanish,
Portuguese and Chinese, simplified (`zh`) and traditional (`zh-Hant`). A computer set to
Chinese for Taiwan, Hong Kong or Macau gets the traditional one.

`locale/lang/` is the base every package shares: the languages, which one the
computer asks for (`EXTRABLOCKER_LANG` first, and on a Mac under sudo the language of
the person who ran sudo), CLDR's plural forms, filling in `{name}`, and the shared
texts, one JSON file per language. It imports nothing of Extra Blocker's, so `core`,
`protect`, `install`, `service` and `store` print in the program's language. The
command and the app choose it once with `locale.Use`, and it is English until then.
`locale/` adds the words both programs show (`locale/say.go`). Each program keeps the
rest of its texts itself, `app/frontend/lang/` and `cmd/extrablocker/lang/`.
`extrablocker --lang de` chooses another language for one command.
The app's picker at the bottom left of Overview chooses one for the app and keeps it
(see The app).

- **The text file** writes its keys and its days in English (`mon-fri 09:00-17:00`,
  `every day`, `weekdays`, `weekends`) in every language, and its comments in the
  person's language. The menu writes times the same way. The DNS services list is
  called "DNS services" in the file. For `type: dns`, the color is internal and an
  omitted schedule means every minute of the week. A file with both still loads.
  Explicit partial or empty schedules remain visible to preserve their coverage.
  Empty exceptions and apps sections are omitted for DNS lists.
- **What macOS calls its settings and buttons** (System Settings, Device Management,
  Install) is in the Mac's language in every text, also when Extra Blocker speaks
  another, since those are the words on the screen. A text writes `{mac.settings}`, and
  the names are the `mac.` texts in `locale/lang/`, spelled as in macOS 27.
  `install.sh` has the few it needs. On a Mac in a language Extra Blocker does not speak
  they are in Extra Blocker's own. `EXTRABLOCKER_MAC_LANG` stands in for the Mac's language
  in tests and pictures.
- **The recovery report** is put in words after the DNS is back, so finding the
  language never holds recovery up.
- **The service's notifications** about closed apps are in the language of the
  person they are for, read from that person's own settings.
- **`install.sh` and `install.ps1`** carry their own texts, since nothing else of
  Extra Blocker is on the computer when they run. `--lang` (`-Lang`) chooses, then
  `EXTRABLOCKER_LANG`, then the system's language, then English, and the choice is passed
  on to `extrablocker install`. The website's install lines end with the page's
  language.
- **The Mac package** has its pages and its choices' texts in
  `packaging/macos/resources/<language>.lproj`, so Installer shows the person's
  language, and English otherwise.

English only: what the root service reports about itself (its status problems and
its log), the technical errors underneath (DNS settings, the resolver), the comments in the files the installer writes, `INSTALL.txt` in the Windows
and Linux packages, and the profile's name in System Settings, "Extra Blocker: secure
DNS off", which the app's guide names as it is.

## The app

A light sidebar with Overview, DNS protection, Configuration file, the lists and "New
list". No accent colour: buttons and tabs are black (light when dark), and colour means something,
the lists' own colours, red for blocking and green for open. In the
sidebar a list's dot is filled while it blocks and hollow when it does not, as in the menu
bar, and a paused list has a pause mark. The header with the
title, the status, the tabs and the padlock stays at the top.

- **Websites:** each list has one field that searches it and adds what was typed
  (Block, Add). The hint stays quiet while the text matches rules, says
  "Already in the list." for an exact match, and checks the domain only when nothing
  matches. While locked an exception cannot be added, but the field still searches.
  Enter adds like the button, once even if held. The heading counts the matches,
  long lists draw 250 rules at a time with "Show more", and each list scrolls on its own.
- **Apps:** "Blocks 3 apps" (closed within 15 seconds while the list is active) and
  "Add", where Add has two sources. "On this computer"
  is the installed apps with their icons, from both Applications folders, folders
  inside them and `/System/Applications` (Apple's own apps, with the names Finder
  shows and a `platform:` rule, which survives updates). The folders are read each time
  the page is drawn, and a folder without an `Info.plist` is what is left of an
  uninstalled app, so an app that is gone leaves this list. A blocked app stays under
  "Blocks 3 apps" when it is uninstalled, and is closed again if it is reinstalled.
  "From Homebrew" is Homebrew's list, most installed first,
  without the apps already on the computer. Adding one downloads it, checks
  Homebrew's checksum when there is one, opens it read only (dmg, zip, tar or pkg),
  reads the signature and the icon and throws the file away: nothing is installed.
  The list is fetched at most once a day and kept in `~/Library/Caches/ExtraBlocker`.
  Each row shows how big the download is. Homebrew does not say, so the server that has
  the file is asked with a HEAD request, which fetches nothing, only for rows that stay on
  screen and at most four at a time (`app/caskinfo.go`): those servers see the computer's
  address while the list is browsed. The size is kept in the same folder until the file
  changes, a week for an address without a checksum, and is left out when the server does
  not tell. An app that has been added once has its icon there, the others a letter.
  A download can be cancelled at any step, and then nothing is added or left behind.
  The list draws 150 apps, and ten more each time its end is reached. In a test version
  and outside macOS the tab says that no apps are closed.
  The grey line above the list says whether Santa is used, and Read more opens a guide
  (`app/frontend/santa.js`) with the two steps, installing and approving, that notices
  by itself when each is done. Install opens Terminal with Homebrew's command, where the
  password is typed. Without Homebrew the button opens brew.sh, and an account that is
  not an administrator gets only the command. In development mode nothing is installed.
- **Schedule:** a week capped in height and, beside it, the same schedule as a list of
  times. In the week, drag on free time to add a block, drag a block's top or bottom
  edge to change it, drag its middle to move it (also to another day), and its cross
  removes it, in quarter hours. "Now" is a line with a dot and the time on the axis.
  In the list, days and times are set to the minute, or "All day", and
  Weekdays, Weekends or Every day sets several days at once. Both change one draft, and
  parts nobody touched keep their exact minutes. Undo and Redo (Cmd/Ctrl Z, with
  Shift to redo) step through the last 50 edits, and the week's total shows before and
  after the edit. A draft survives the padlock closing, and saving checks first that
  nobody saved a newer schedule in between.
- **Pause:** a switch beside a list's name, in both layouts. Turning a list on is always
  allowed. Pausing needs the padlock and lasts an hour or until 06:00, and then the
  list turns itself on. "Turn off" keeps it off until someone turns it on. The resolver,
  Santa, closing apps and the command all leave a paused list out (`core.WithoutPaused`).
  The DNS services list cannot be paused, and a Cold Turkey import gives lists without a
  pause.
- **Simulate:** the time at the top right says "Now" and offers to simulate another
  time. While a time is simulated it is orange, says "Simulating" and has the way back
  to now. It only changes what the app shows, since blocking follows the real clock, and
  a note says that it uses the current block lists. It needs the padlock open: while
  locked the time is not shown either, and locking, or the unlock running out, goes back to now.
- **Padlock button:** gold while unlocked, when it locks, and plain while locked.
- **Language** is available on every page below the sidebar status. The button
  shows a globe and the current language code, such as SV. The translation note
  stays on Overview. The menu opens above the button and offers the computer's language first, which is the default
  and follows the system, and then the 9 languages by their own names, in the
  website's order. A choice changes every text at once, and an edited schedule or configuration file stays as it is. A chosen
  language keeps the computer's region, so the clock and the first day of the week
  stay the same. Like the appearance, the window keeps the choice (`localStorage`)
  and Go follows it with what it writes and the View menu. Wails' own menus (the app
  menu and Edit) stay in English, and the About box in the computer's language.
- **Not installed:** without the service the app shows only the line that installs
  Extra Blocker, for Terminal or PowerShell, with a button that copies it. Once the
  service runs the app finds it by itself.
- **DNS protection:** the protections and their state. Only the person can install the
  browser profile on a Mac, so while it is missing its row has Install. That opens
  the wizard's step for it, built like the permission guides in other Mac apps: it says
  why, hands the profile to macOS and opens System Settings where it waits
  (`x-apple.systempreferences:com.apple.Profiles-Settings.extension`, which Apple does
  not document, so the guide also names the place), lists the clicks that are left
  and notices by itself when the profile is in. System Settings reads the list of
  downloaded profiles only when it opens that page, so the app first quits one that is
  already open. Then it puts its own window beside it (`app/beside.go`), which needs no
  permission. A protection whose plan is not ready
  says "not on yet", since there is nothing to fix. The documentation on the website
  explains the three layers under "How the protection works", and
  `extrablocker protect plan` shows the technical plan.
- **Configuration file** (`app/frontend/text.js`): every list as one text. While it is
  edited, a band above it says that nothing is saved yet and what needs unlocking. With
  an error the band says what is wrong, the line is marked and Save and use is off.
  Import reads the file first and shows its lists and the lists that go away. From
  there it can be saved at once or put in the box to review. A file with errors, or one
  that loosens while the padlock is locked, can only be reviewed.
- **Responsive:** narrower windows get a narrower sidebar, long list names wrap
  instead of being cut, and below about 860 pixels the two lists stack, the page
  scrolls and each list keeps its own scroll. The title keeps clear of the buttons at
  the top right, and when that leaves it too little room, the padlock leaves
  out its minutes and the way back from a simulated time is a cross. Tighter still,
  only the time itself is left, orange when it is simulated.

View (Ctrl/Cmd 1 and 2) switches to a fixed sidebar with the lists as chips. View also
chooses the appearance: light, dark or the same as the system. The dark theme is a
deep night blue with the logo's green turned to mint, and the lists' own colours
lifted a little so they still stand out. Like the layout, the choice is kept by the
window (`localStorage`), and `theme.go` follows it with the check in the menu, the
window's background and, on Windows, the title bar.

## Closing apps

Every 15 seconds (`service.AppInterval`) the service (macOS) looks at the running
programs if a list with apps is active, and closes the ones the list blocks. An app that
was open when the list started, or when it was added to the list, gets SIGTERM and, ten
seconds later if the same program is still there, SIGKILL. An app opened while it is
already blocked gets SIGKILL at once. Without Santa nothing stops an app from starting,
so it can be open for up to 15 seconds. The person gets a notification saying what
was closed and until when the list lasts, at most once per app every ten minutes.
Five minutes before a list with apps starts, a notification names the apps of it
that are running, so there is time to save (`apps/`).

- **What matches.** Signed apps by their code signature, read from the program file
  wherever it lies (signing identifier and team, every program of a team, or
  one of Apple's own by identifier). Unsigned and path apps by where the program file
  lies, never wider than the rule's folder. The signature reader agrees with
  `codesign` for every app on this Mac. The kernel says which file a program runs from
  (`proc_pidpath`), since `ps` shows no folder for one started as `./Name`. An app whose
  signature has been removed or replaced is not recognised.
- **What is never touched.** Programs of root and the system's own users, programs
  under `/System`, `/usr`, `/bin`, `/sbin` and `/Library/Apple` (Finder, the Dock,
  loginwindow and their helpers), except Apple's apps in `/System/Applications` and
  Safari. Never loginwindow, Finder, the Dock or
  WindowServer, never Extra Blocker itself. Terminal can be blocked: `sudo extrablocker
  stop` works from any other terminal.
- **What it costs.** Nothing while no active list has apps: the running programs are
  not even listed. Otherwise one `ps` every 15 seconds (about 0.03 s) and each program file's signature read
  once per version.
- **Unsaved work.** SIGTERM ends most apps at once, without asking to save. Apps that
  save on their own lose little. The warning five minutes ahead is the way to save
  the rest.
- **Not in development mode**, and not on Linux or Windows. `sudo extrablocker stop`
  stops the service, so closing stops too.
- **CrossOver.** A game in CrossOver runs as Wine from inside CrossOver, not from the
  wrapper app, so a path rule for the wrapper only closes what runs from the wrapper.

## Santa

Santa is North Pole Security's binary authorization system for macOS. It is optional
and does not come with Extra Blocker. When it is installed and approved the service uses
it by itself (`service/santa.go`), and the apps in an active list cannot start at all.
Closing apps goes on either way, since Santa does not stop what is already running.

- **Installing.** `brew install --cask santa`, or the guide in the app. The person then
  approves the system extension (General, Login Items & Extensions) and turns on `com.northpolesec.santa.daemon` under
  Full Disk Access. Extra Blocker never installs or updates it by itself.
- **What Extra Blocker does with it.** Only block rules, for the apps of the lists that
  are active now: signing ID, team ID and, for Apple's own apps, `platform:`. The rules
  follow the lists every 15 seconds and when a list changes, in the background, so a
  Santa that does not answer holds nothing up. It never changes Santa's mode: Lockdown
  would stop every app without an allow rule.
- **What it cannot stop.** Apps by path (CrossOver) and unsigned apps cannot be Santa
  rules. They are only closed, and the app marks them "Closed within 15 seconds". So are
  apps whose rule Santa does not hold, such as when a company manages it.
- **Whose rules.** Before a rule is added Santa is asked whether it has one for that
  app. One that was there already is somebody else's and is left alone. Extra Blocker's
  own are recorded in `santa-rules.json` in the service folder before they are added, so
  none is left behind, and only those are removed, unless someone has changed them.
- **Never blocked.** What closing apps never touches, such as Finder. A `platform:` rule is only made for an app in
  `/System/Applications` or Safari, so no other part of macOS can be stopped.
- **Stop and uninstall.** Both remove Extra Blocker's rules and leave Santa installed. If
  Santa does not answer the rules stay recorded, and the service removes them later.

## Rules for changes

Correct code does not make a policy survivable. These rules follow from the two goals
and are easy to break by accident.

- **The Cold Turkey export is the source of truth.** Anything that keeps policy
  outside it must be cleared by `import`, or it drifts.
- **Never widen a rule.** A URL path or a keyword must not become a block of a whole
  domain. Report what cannot be translated instead of approximating it.
- **Adding a block stays unprivileged, removing stays privileged.** Friction belongs
  on undoing, not on committing.
- **Recovery does not depend on a healthy installation.** `stop` gives the DNS back
  first, reports damage afterwards and works with DNS completely dead.
- **System DNS is never pointed at the resolver before it has answered a health
  query**, and the original settings of every network service are saved first.
- **The daily account cannot change anything that runs as root.**
- **Text that people read** (the app, the command, the installers, the website) has
  no semicolons, no dashes, no center dots and no needless capitals. The dot in a
  foreign name written in Chinese is spelling and stays.
- **This README is the recovery reference** and must stay accurate.
- **The website** is written from `docs/i18n/` by `node docs/i18n/build.js`, and
  `--check` must pass. Its install lines follow `install.sh` and `install.ps1`, its
  front page stays short with the details in `documentation.html`, and it does not
  name Cold Turkey. Both pages offer the package to download and the install line for
  each system. For phones, the Mobile tab (chosen by itself on a phone) and Requirements
  recommend Lock Me Out on Android. The documentation describes the app first and keeps
  the commands together under Using the terminal, except `stop`, which stays visible
  under Pause blocking. Texts name the app's buttons with `{{app:key}}`, so they always
  match it.
  The four screenshots in `docs/images/app/` for each language use the app in dark
  mode at 1080 × 660 and 3× resolution, with example lists at 01:20 on Tuesday.
  The documentation has three smaller ones, `locked`, `unlocked` and `checks`, from a
  window 860 wide without the sidebar, 1200 pixels wide. None of them says Development
  mode, since people never see that. Neither the website nor this file says what
  has been tested where.
  Use the preview with sample data only. Check that enlarged images stay dark.
  The English schedule also appears above.

Before an import, read the export without importing it and check what it does to
essential services at a normal working hour and at night. `extrablocker import` shows
the lists and asks before it replaces anything, and `extrablocker demo --from
<file.ctbbl>` puts them in development mode, where nothing is blocked. This check has
caught real problems that no test could.

## Tests

```bash
go test ./...
(cd app && go test -count=1)
node docs/i18n/build.js --check
```

With an older Mac SDK that lacks `SecTrustCopyCertificateChain`, use the linker
flags from `build.sh` for the desktop tests on a Mac that has the symbol at runtime.

```bash
(cd app && CGO_LDFLAGS="-framework UniformTypeIdentifiers -Wl,-U,_SecTrustCopyCertificateChain" go test -count=1)
```

Tests that need the personal export skip when it is absent. The suite includes the real `extrablockerd` in dev mode, the real
`extrablocker` against it, dig as an independent client, the padlock (refused while
locked, refused with an unlock file others can write, allowed while unlocked), and
the real export through the service compared with the core. The app has its own
tests (`cd app && go test`: real app icons, and every list of the real export through
the week editor unchanged to the minute) and, when Node is available, the interface
suite with a disposable sample policy
(every page in both layouts, locked and unlocked, the header fixed, the week drawable
only when unlocked, and the language picker, with the choice kept when
the window opens again). The `protect` tests run whole firewall trials on a pretend Mac,
where pfctl, launchctl and sysctl are scripts that keep their state in files, and
the launchd job's script with the real sh. The
`accounts` tests run on a pretend Linux. `packaging/linux/try-accounts.sh` tries the same
on real accounts in throwaway containers of Ubuntu, Debian and Fedora. The
`apps` tests compare the signature reader with `codesign` for every app on this Mac,
check what is closed and what never is, and close a real program the test starts
itself.

## Publishing

1. `EXTRABLOCKER_LINUX=user@computer sh build.sh` builds and tests everything and leaves the six packages and
   `SHA256SUMS` in `dist/release`.
2. `gh release create v0.1.0 dist/release/*` publishes them. The tag must be `v` and the
   version in `version/version.go`, since updates are fetched by it. The install lines always
   take the latest release and find its packages through `SHA256SUMS`, so that name
   must stay the same. The website's download buttons name the version in
   `version/version.go`, so after raising it run `node docs/i18n/build.js`, and publish
   the website after the release.
3. GitHub Pages serves the website in `docs/` (Settings, Pages, branch `main`, folder
   `/docs`): a short front page and `documentation.html` with the details, in 9 languages
   built by `node docs/i18n/build.js` from `docs/i18n/`. Their
   install lines must match `install.sh` and `install.ps1`.

The landing page renders Earth from `docs/earth/`. The scroll positions of the
opening chapter and the night section set sunrise and sunset. The framed Sun follows
an illustrative early November arc. Cloud motion and star rotation are intentionally
slowed. A static image covers loading and browsers without WebGL. On reload the
page can reuse a frame stored in the same tab. No location request is made.

The Earth textures use NASA [Blue Marble](https://assets.science.nasa.gov/content/dam/science/esd/eo/images/bmng/bmng-topography/july/world.topo.200407.3x21600x10800.jpg),
[Black Marble](https://assets.science.nasa.gov/content/dam/science/esd/eo/images/imagerecords/144000/144898/BlackMarble_2016_3km.jpg)
and [cloud imagery](https://assets.science.nasa.gov/content/dam/science/esd/eo/content-feature/bluemarble/images/cloud_combined_2048.jpg).
The star positions come from [Olaf Frohn’s D3 Celestial catalog](https://github.com/ofrohn/d3-celestial/blob/master/data/stars.8.json).
Each record in `stars.bin` contains four little endian floats for right ascension,
declination, magnitude and color index.

The lights use [Natural Earth populated places](https://www.naturalearthdata.com/downloads/10m-cultural-vectors/10m-populated-places/)
to group nearby lights and estimate local switching times. These are illustrative
times. To regenerate the timing table run `python3 tools/city-lights.py ne_10m_populated_places_simple.geojson`
with NumPy and Pillow. Use the same November declination as the renderer.
The website shares `docs/images/social.jpg` with localized descriptions. The
repository preview uses `docs/images/github.jpg` in GitHub Settings.

The packages are not signed. An Apple Developer ID and a Windows certificate cost
money, so the website explains how to open them anyway, and the install lines fetch
with curl and PowerShell instead.

## License

MIT, see `LICENSE`.
