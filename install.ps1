# Extra Blocker: install on Windows.
#
#   irm https://raw.githubusercontent.com/3h4/extrablocker/main/install.ps1 | iex
#                         fetches the latest version from GitHub
#   iex "& { $(irm https://raw.githubusercontent.com/3h4/extrablocker/main/install.ps1) } -Lang de"
#                         the same, speaking German (the website adds the language of
#                         its page)
#   powershell -ExecutionPolicy Bypass -File install.ps1
#                         the programs beside the script, otherwise the latest version
#   powershell -ExecutionPolicy Bypass -File install.ps1 -From FOLDER
#                         the programs in FOLDER
#   $env:EXTRABLOCKER_URL = 'https://...'
#                         fetches from another address with SHA256SUMS and the packages
#
# From the internet it fetches SHA256SUMS first and then the archive for Windows,
# which must match it and is unpacked. The programs are checked against SHA256SUMS
# and installed with "extrablocker install" as an administrator. It shows what will
# happen and asks before anything changes. -Plan only shows it. -Pause waits for enter
# at the end, for a window that closes with the script (Install.cmd).
#
# -Lang is the language to speak (en sv de ja fr es pt zh zh-Hant).
# Without it EXTRABLOCKER_LANG, then Windows' own language, then English. It is passed
# on to "extrablocker install". The texts are in this file, since nothing else of
# Extra Blocker is on the computer yet when it runs.
param([string]$From = $PSScriptRoot, [switch]$Plan, [string]$Lang = '', [switch]$Pause)
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
# Windows PowerShell 5.1 does not always offer TLS 1.2, which GitHub requires.
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$ReleaseUrl = 'https://github.com/3h4/extrablocker/releases/latest/download'

# The texts, one table per language.
$Texts = @{
    en = @{ # English
        only64 = 'Only 64-bit Windows is supported.'
        fetchFrom = 'Fetching Extra Blocker from {0}'
        noPackageWin = 'SHA256SUMS at {0} has no package for Windows'
        fetching = 'Fetching {0}'
        badSum = '{0} does not match SHA256SUMS, stopping.'
        sumOK = '{0} matches SHA256SUMS.'
        notFoundWin = 'Cannot find extrablocker.exe and extrablockerd.exe in {0}'
        wrongSum = 'Wrong checksum for {0}'
        sumsLack = 'SHA256SUMS lacks {0}'
        sumsOK = 'The checksums match.'
        noSumsFile = 'The package from {0} has no SHA256SUMS, stopping.'
        unchecked = 'Note: no SHA256SUMS in {0}, the programs are not checked.'
        needAdminWin = 'The installation needs an administrator. Windows asks.'
    }
    zh = @{ # Chinese, simplified
        only64 = '只支持 64 位 Windows。'
        fetchFrom = '正在从 {0} 下载 Extra Blocker'
        noPackageWin = '{0} 上的 SHA256SUMS 中没有适用于 Windows 的软件包'
        fetching = '正在下载 {0}'
        badSum = '{0} 与 SHA256SUMS 不符，已停止。'
        sumOK = '{0} 与 SHA256SUMS 相符。'
        notFoundWin = '在 {0} 中找不到 extrablocker.exe 和 extrablockerd.exe'
        wrongSum = '{0} 的校验和不对'
        sumsLack = 'SHA256SUMS 中缺少 {0}'
        sumsOK = '校验和相符。'
        noSumsFile = '来自 {0} 的软件包没有 SHA256SUMS，已停止。'
        unchecked = '注意：{0} 中没有 SHA256SUMS，不会检查这些程序。'
        needAdminWin = '安装需要管理员。Windows 会询问。'
    }
    'zh-Hant' = @{ # Chinese, traditional
        only64 = '只支援 64 位元 Windows。'
        fetchFrom = '正在從 {0} 下載 Extra Blocker'
        noPackageWin = '{0} 上的 SHA256SUMS 中沒有適用於 Windows 的套件'
        fetching = '正在下載 {0}'
        badSum = '{0} 與 SHA256SUMS 不符，已停止。'
        sumOK = '{0} 與 SHA256SUMS 相符。'
        notFoundWin = '在 {0} 中找不到 extrablocker.exe 和 extrablockerd.exe'
        wrongSum = '{0} 的總和檢查碼不正確'
        sumsLack = 'SHA256SUMS 中缺少 {0}'
        sumsOK = '總和檢查碼相符。'
        noSumsFile = '來自 {0} 的套件沒有 SHA256SUMS，已停止。'
        unchecked = '注意：{0} 中沒有 SHA256SUMS，不會檢查這些程式。'
        needAdminWin = '安裝需要管理員。Windows 會詢問。'
    }
    es = @{ # Spanish
        only64 = 'Solo se admite Windows de 64 bits.'
        fetchFrom = 'Descargando Extra Blocker de {0}'
        noPackageWin = 'SHA256SUMS en {0} no tiene paquete para Windows'
        fetching = 'Descargando {0}'
        badSum = '{0} no coincide con SHA256SUMS, se detiene.'
        sumOK = '{0} coincide con SHA256SUMS.'
        notFoundWin = 'No se encuentran extrablocker.exe y extrablockerd.exe en {0}'
        wrongSum = 'Suma de verificación incorrecta para {0}'
        sumsLack = 'A SHA256SUMS le falta {0}'
        sumsOK = 'Las sumas de verificación coinciden.'
        noSumsFile = 'El paquete de {0} no tiene SHA256SUMS, se detiene.'
        unchecked = 'Nota: no hay SHA256SUMS en {0}, los programas no se comprueban.'
        needAdminWin = 'La instalación necesita un administrador. Windows lo pide.'
    }
    fr = @{ # French
        only64 = 'Seul Windows 64 bits est pris en charge.'
        fetchFrom = 'Téléchargement d’Extra Blocker depuis {0}'
        noPackageWin = 'SHA256SUMS sur {0} n’a pas de paquet pour Windows'
        fetching = 'Téléchargement de {0}'
        badSum = '{0} ne correspond pas à SHA256SUMS, arrêt.'
        sumOK = '{0} correspond à SHA256SUMS.'
        notFoundWin = 'extrablocker.exe et extrablockerd.exe sont introuvables dans {0}'
        wrongSum = 'Mauvaise somme de contrôle pour {0}'
        sumsLack = 'Il manque {0} dans SHA256SUMS'
        sumsOK = 'Les sommes de contrôle correspondent.'
        noSumsFile = 'Le paquet de {0} n’a pas de SHA256SUMS, arrêt.'
        unchecked = 'Remarque : pas de SHA256SUMS dans {0}, les programmes ne sont pas vérifiés.'
        needAdminWin = 'L’installation demande un administrateur. Windows le demande.'
    }
    pt = @{ # Portuguese
        only64 = 'Só o Windows de 64 bits é suportado.'
        fetchFrom = 'Baixando o Extra Blocker de {0}'
        noPackageWin = 'SHA256SUMS em {0} não tem pacote para Windows'
        fetching = 'Baixando {0}'
        badSum = '{0} não confere com SHA256SUMS, parando.'
        sumOK = '{0} confere com SHA256SUMS.'
        notFoundWin = 'Não foi possível encontrar extrablocker.exe e extrablockerd.exe em {0}'
        wrongSum = 'Soma de verificação errada para {0}'
        sumsLack = 'Falta {0} no SHA256SUMS'
        sumsOK = 'As somas de verificação conferem.'
        noSumsFile = 'O pacote de {0} não tem SHA256SUMS, parando.'
        unchecked = 'Observação: não há SHA256SUMS em {0}, os programas não são verificados.'
        needAdminWin = 'A instalação precisa de um administrador. O Windows pergunta.'
    }
    de = @{ # German
        only64 = 'Nur 64-Bit-Windows wird unterstützt.'
        fetchFrom = 'Extra Blocker wird von {0} geladen'
        noPackageWin = 'SHA256SUMS bei {0} hat kein Paket für Windows'
        fetching = '{0} wird geladen'
        badSum = '{0} passt nicht zu SHA256SUMS, Abbruch.'
        sumOK = '{0} passt zu SHA256SUMS.'
        notFoundWin = 'extrablocker.exe und extrablockerd.exe sind nicht in {0}'
        wrongSum = 'Falsche Prüfsumme für {0}'
        sumsLack = 'In SHA256SUMS fehlt {0}'
        sumsOK = 'Die Prüfsummen passen.'
        noSumsFile = 'Das Paket von {0} hat keine SHA256SUMS, Abbruch.'
        unchecked = 'Hinweis: keine SHA256SUMS in {0}, die Programme werden nicht geprüft.'
        needAdminWin = 'Die Installation braucht einen Administrator. Windows fragt.'
    }
    ja = @{ # Japanese
        only64 = '64 ビットの Windows だけに対応しています。'
        fetchFrom = '{0} から Extra Blocker をダウンロードしています'
        noPackageWin = '{0} の SHA256SUMS に Windows 用のパッケージがありません'
        fetching = '{0} をダウンロードしています'
        badSum = '{0} は SHA256SUMS と一致しません。中止します。'
        sumOK = '{0} は SHA256SUMS と一致しています。'
        notFoundWin = '{0} に extrablocker.exe と extrablockerd.exe が見つかりません'
        wrongSum = '{0} のチェックサムが違います'
        sumsLack = 'SHA256SUMS に {0} がありません'
        sumsOK = 'チェックサムは一致しています。'
        noSumsFile = '{0} からのパッケージに SHA256SUMS がありません。中止します。'
        unchecked = '注意: {0} に SHA256SUMS がないため、プログラムは確認されません。'
        needAdminWin = 'インストールには管理者が必要です。Windows が尋ねます。'
    }
    sv = @{ # Swedish
        only64 = 'Bara 64-bitars Windows stöds.'
        fetchFrom = 'Hämtar Extra Blocker från {0}'
        noPackageWin = 'SHA256SUMS hos {0} har inget paket för Windows'
        fetching = 'Hämtar {0}'
        badSum = '{0} stämmer inte med SHA256SUMS, avbryter.'
        sumOK = '{0} stämmer med SHA256SUMS.'
        notFoundWin = 'Hittar inte extrablocker.exe och extrablockerd.exe i {0}'
        wrongSum = 'Fel kontrollsumma för {0}'
        sumsLack = 'SHA256SUMS saknar {0}'
        sumsOK = 'Kontrollsummorna stämmer.'
        noSumsFile = 'Paketet från {0} har ingen SHA256SUMS, avbryter.'
        unchecked = 'Obs: ingen SHA256SUMS i {0}, programmen kontrolleras inte.'
        needAdminWin = 'Installationen kräver en administratör. Windows frågar.'
    }
}

# The language: -Lang, EXTRABLOCKER_LANG, Windows' own, English.
if (-not $Lang) { $Lang = $env:EXTRABLOCKER_LANG }
if (-not $Lang) { $Lang = (Get-UICulture).Name }
# Chinese is traditional when the tag says so, or in Taiwan, Hong Kong and Macau.
if ($Lang -match '^zh[-_](Hant|TW|HK|MO)') { $Lang = 'zh-Hant' }
else { $Lang = ($Lang -split '[-_.@]')[0].ToLower() }
if (-not $Texts.ContainsKey($Lang)) { $Lang = 'en' }

# Say is a text in the language with {0} and the rest filled in.
function Say([string]$Key) {
    $t = $Texts[$Lang][$Key]
    if (-not $t) { $t = $Texts['en'][$Key] }
    return ($t -f $args)
}

if (-not [Environment]::Is64BitOperatingSystem) { throw (Say 'only64') }
$arch = 'amd64'

function Test-Programs([string]$Dir) {
    if (-not $Dir) { return $false }
    $c = (Test-Path (Join-Path $Dir "extrablocker-windows-$arch.exe")) -or (Test-Path (Join-Path $Dir 'extrablocker.exe'))
    $d = (Test-Path (Join-Path $Dir "extrablockerd-windows-$arch.exe")) -or (Test-Path (Join-Path $Dir 'extrablockerd.exe'))
    return ($c -and $d)
}

# Through irm | iex there is no script folder, so the programs come from the release.
$url = $env:EXTRABLOCKER_URL
if (-not $url -and -not (Test-Programs $From)) { $url = $ReleaseUrl }
if ($url) {
    $url = $url.TrimEnd('/')
    $work = Join-Path $env:TEMP ('extrablocker-' + [guid]::NewGuid())
    New-Item -ItemType Directory -Path $work | Out-Null
    Write-Host (Say 'fetchFrom' $url)
    $list = Join-Path $work 'SHA256SUMS'
    Invoke-WebRequest -Uri "$url/SHA256SUMS" -OutFile $list -UseBasicParsing
    $hash = $null
    $name = $null
    foreach ($line in Get-Content $list) {
        if ($line -cmatch "^([0-9a-f]{64})  \*?(ExtraBlocker-[0-9][0-9A-Za-z.+_-]*-windows-$arch\.zip)$") {
            $hash = $Matches[1]
            $name = $Matches[2]
            break
        }
    }
    if (-not $name) { throw (Say 'noPackageWin' $url) }
    Write-Host (Say 'fetching' $name)
    $zip = Join-Path $work $name
    Invoke-WebRequest -Uri "$url/$name" -OutFile $zip -UseBasicParsing
    if ((Get-FileHash -Path $zip -Algorithm SHA256).Hash.ToLower() -ne $hash) {
        throw (Say 'badSum' $name)
    }
    Write-Host (Say 'sumOK' $name)
    Expand-Archive -Path $zip -DestinationPath $work
    $From = Join-Path $work ($name -replace '\.zip$', '')
}
if (-not $From) { $From = (Get-Location).Path }
# The whole path, since an administrator's window starts in another folder.
if (Test-Path -LiteralPath $From) { $From = Convert-Path -LiteralPath $From }

$cli = Join-Path $From "extrablocker-windows-$arch.exe"
if (-not (Test-Path $cli)) { $cli = Join-Path $From 'extrablocker.exe' }
$daemon = Join-Path $From "extrablockerd-windows-$arch.exe"
if (-not (Test-Path $daemon)) { $daemon = Join-Path $From 'extrablockerd.exe' }
if (-not (Test-Path $cli) -or -not (Test-Path $daemon)) { throw (Say 'notFoundWin' $From) }

# Both programs must be listed and match. A download without SHA256SUMS is refused.
$sums = Join-Path $From 'SHA256SUMS'
if (Test-Path $sums) {
    $want = @((Split-Path $cli -Leaf), (Split-Path $daemon -Leaf))
    $checked = 0
    foreach ($line in Get-Content $sums) {
        $parts = $line -split '\s+', 2
        if ($parts.Count -ne 2) { continue }
        $file = $parts[1].TrimStart('*')
        if ($want -contains $file) {
            $actual = (Get-FileHash -Path (Join-Path $From $file) -Algorithm SHA256).Hash.ToLower()
            if ($actual -ne $parts[0].ToLower()) { throw (Say 'wrongSum' $file) }
            $checked++
        }
    }
    if ($checked -ne 2) { throw (Say 'sumsLack' ($want -join ', ')) }
    Write-Host (Say 'sumsOK')
} elseif ($url) {
    throw (Say 'noSumsFile' $url)
} else {
    Write-Host (Say 'unchecked' $From)
}

# The dot is for a folder that ends with a backslash, which would take a quote after it along.
$folder = Join-Path $From '.'
$principal = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
if ($Plan) {
    & $cli install --from $folder --lang $Lang --plan
} elseif ($principal.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    $wait = @()
    if ($Pause) { $wait = @('--pause') }
    & $cli install --from $folder --lang $Lang @wait
} else {
    Write-Host (Say 'needAdminWin')
    # Start-Process puts no quotes around an argument with spaces. The new window closes with
    # the program, so --pause keeps it open until somebody has read it.
    Start-Process -FilePath $cli -ArgumentList 'install', '--from', "`"$folder`"", '--lang', $Lang, '--pause' -Verb RunAs -Wait
}
