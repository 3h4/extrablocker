#!/bin/sh
# Extra Blocker: install on macOS or Linux.
#
#   curl -fsSL https://raw.githubusercontent.com/3h4/extrablocker/main/install.sh | sh
#                                      fetches the latest version from GitHub
#   ... | sh -s -- --lang de           the same, speaking German (the website adds
#                                      the language of its page)
#   sh install.sh                      the programs beside the script (such as dist/),
#                                      otherwise the latest version from GitHub
#   sh install.sh --from FOLDER        the programs in FOLDER
#   EXTRABLOCKER_URL=https://... sh install.sh
#                                      fetches from another address with SHA256SUMS
#                                      and the packages
#
# From the internet it fetches SHA256SUMS first and then the package for the
# computer, which must match it. On macOS that is the installer package, which runs
# with installer. If the account is not an administrator, the script asks for an
# administrator's name and password, and macOS runs installer with them. On Linux
# the archive is unpacked and the programs in it are installed as from a folder.
#
# Programs in a folder are checked against SHA256SUMS and installed with
# "extrablocker install" as an administrator. It shows what will happen and asks
# before anything changes. Other flags are passed on.
#
#   --plan        shows what would happen and changes nothing
#   --yes         asks nothing
#   --lang CODE   the language to speak: en sv de ja fr es pt zh zh-Hant.
#                 Without it EXTRABLOCKER_LANG, then the computer's language, then
#                 English. It is passed on to "extrablocker install".
#
# The texts are in this file, since nothing else of Extra Blocker is on the computer
# yet when it runs, English first and the other 8 languages after it.
set -eu

script_url=https://raw.githubusercontent.com/3h4/extrablocker/main/install.sh
release_url=https://github.com/3h4/extrablocker/releases/latest/download

# The language: --lang, EXTRABLOCKER_LANG, the computer's, English.
lang=""
lang_given=no
prev=""
for a in "$@"; do
    case "$prev" in --lang) lang=$a; lang_given=yes ;; esac
    case "$a" in --lang=*) lang=${a#--lang=}; lang_given=yes ;; esac
    prev=$a
done
if [ -z "$lang" ]; then lang=${EXTRABLOCKER_LANG:-}; fi
if [ -z "$lang" ] && [ "$(uname -s)" = Darwin ]; then
    lang=$(defaults read -g AppleLanguages 2>/dev/null | sed -n '2s/[[:space:]",]//gp' || true)
fi
if [ -z "$lang" ]; then lang=${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}; fi
# language_of is the language for a tag such as sv-SE, nothing when it is none of the 9.
# Chinese is traditional when the tag says so, or in Taiwan, Hong Kong and Macau.
language_of() {
    tag=$(printf '%s' "$1" | tr '[:upper:]_' '[:lower:]-')
    case "$tag" in
        zh-hans*) tag=zh ;;
        zh-hant* | zh-tw* | zh-hk* | zh-mo*) tag=zh-Hant ;;
        *) tag=$(printf '%s' "$tag" | sed 's/[-.@].*//') ;;
    esac
    case "$tag" in
        en | sv | de | ja | fr | es | pt | zh | zh-Hant) printf '%s' "$tag" ;;
    esac
}
lang=$(language_of "$lang")
if [ -z "$lang" ]; then lang=en; fi

# What macOS calls its settings, in the Mac's own language and not the one --lang
# chooses, since those are the words on the screen. The same names are in locale/lang.
mac_lang=${EXTRABLOCKER_MAC_LANG:-}
if [ -z "$mac_lang" ] && [ "$(uname -s)" = Darwin ]; then
    mac_lang=$(defaults read -g AppleLanguages 2>/dev/null | sed -n '2s/[[:space:]",]//gp' || true)
fi
mac_lang=$(language_of "$mac_lang")
case "${mac_lang:-$lang}" in
    sv)
        mac_settings="Systeminställningar"
        mac_general="Allmänt"
        mac_devices="Enhetshantering"
        mac_applications="Appar"
        ;;
    de)
        mac_settings="Systemeinstellungen"
        mac_general="Allgemein"
        mac_devices="Geräteverwaltung"
        mac_applications="Programme"
        ;;
    ja)
        mac_settings="システム設定"
        mac_general="一般"
        mac_devices="デバイス管理"
        mac_applications="アプリケーション"
        ;;
    fr)
        mac_settings="Réglages Système"
        mac_general="Général"
        mac_devices="Gestion de l’appareil"
        mac_applications="Applications"
        ;;
    es)
        mac_settings="Ajustes del Sistema"
        mac_general="General"
        mac_devices="Gestión de dispositivos"
        mac_applications="Aplicaciones"
        ;;
    pt)
        mac_settings="Ajustes do Sistema"
        mac_general="Geral"
        mac_devices="Gerenciamento de Dispositivo"
        mac_applications="Aplicativos"
        ;;
    zh)
        mac_settings="系统设置"
        mac_general="通用"
        mac_devices="设备管理"
        mac_applications="应用程序"
        ;;
    zh-Hant)
        mac_settings="系統設定"
        mac_general="一般"
        mac_devices="裝置管理"
        mac_applications="應用程式"
        ;;
    *)
        mac_settings="System Settings"
        mac_general="General"
        mac_devices="Device Management"
        mac_applications="Applications"
        ;;
esac

# The texts, one function per language. %s is filled in.
texts_en() { # English
    m_cpu='Unknown processor: %s'
    m_os='This script is for macOS and Linux. On Windows, use install.ps1'
    m_fromNeeds='--from needs a folder'
    m_langNeeds='--lang needs a language, such as --lang de'
    m_yesno='[y/N]'
    m_yes='y yes'
    m_adminName='Name of an administrator: '
    m_noAccount='There is no account called %s.'
    m_notAdmin='%s is not an administrator on this computer.'
    m_password='Password for %s: '
    m_loginFailed='Could not sign in as %s. Wrong password?'
    m_fetchFrom='Fetching Extra Blocker from %s'
    m_noSums='Could not fetch SHA256SUMS from %s'
    m_noPackage='SHA256SUMS at %s has no package for %s'
    m_macTitle='Extra Blocker %s for macOS'
    m_macPrograms="The programs extrablocker and extrablockerd go in /usr/local/bin, and the app in ${mac_applications}."
    m_macService='The service becomes the computer'\''s DNS, but only after it has answered a health check. The old DNS settings are saved first.'
    m_macProfile='A profile that turns off secure DNS in the browsers opens for your approval.'
    m_recovery='If something goes wrong, this command gives the DNS back at once:'
    m_askInstall='Install Extra Blocker %s?'
    m_cancelled='Cancelled, nothing was changed.'
    m_needAdmin='Your account is not an administrator, so the name and password of an administrator are needed.'
    m_fetching='Fetching %s'
    m_badSum='%s does not match SHA256SUMS, stopping.'
    m_planOK='The package matches. Without --plan it is installed as an administrator with'
    m_failed='The installation failed. The log is in /var/log/install.log.'
    m_done='Extra Blocker is installed and the service is running.'
    m_approveIntro="One thing needs your approval in ${mac_settings}, since macOS does not let an installer do it:"
    m_approveProfile="The profile that turns off secure DNS in the browsers. It is under ${mac_general}, ${mac_devices}."
    m_appInApps="The Extra Blocker app is in ${mac_applications}."
    m_notFound='Cannot find extrablocker and extrablockerd in %s'
    m_sumsLack='SHA256SUMS lacks %s'
    m_noSumsFile='The package from %s has no SHA256SUMS, stopping.'
    m_unchecked='Note: no SHA256SUMS in %s, the programs are not checked.'
    m_sudo='The installation needs an administrator. sudo asks for the password.'
    m_notAdminHint='If your account is not an administrator: %s'
}
texts_zh() { # Chinese, simplified
    m_cpu='未知处理器：%s'
    m_os='这个脚本适用于 macOS 和 Linux。在 Windows 上请用 install.ps1'
    m_fromNeeds='--from 需要一个文件夹'
    m_langNeeds='--lang 需要一种语言，例如 --lang de'
    m_yesno='[y/N]'
    m_yes='y 是'
    m_adminName='管理员的名称：'
    m_noAccount='没有名为 %s 的账户。'
    m_notAdmin='%s 不是这台电脑的管理员。'
    m_password='%s 的密码：'
    m_loginFailed='无法以 %s 身份登录。密码错误？'
    m_fetchFrom='正在从 %s 下载 Extra Blocker'
    m_noSums='无法从 %s 下载 SHA256SUMS'
    m_noPackage='%s 上的 SHA256SUMS 中没有适用于 %s 的软件包'
    m_macTitle='适用于 macOS 的 Extra Blocker %s'
    m_macPrograms="程序 extrablocker 和 extrablockerd 放在 /usr/local/bin，App 放在“${mac_applications}”中。"
    m_macService='服务会成为电脑的 DNS，但只在回答了健康检查之后。旧的 DNS 设置会先保存起来。'
    m_macProfile='会打开一个关闭浏览器安全 DNS 的描述文件，等你批准。'
    m_recovery='如果出了问题，这个命令会立即交还 DNS：'
    m_askInstall='安装 Extra Blocker %s？'
    m_cancelled='已取消，没有任何改动。'
    m_needAdmin='你的账户不是管理员，所以需要一位管理员的名称和密码。'
    m_fetching='正在下载 %s'
    m_badSum='%s 与 SHA256SUMS 不符，已停止。'
    m_planOK='软件包相符。不加 --plan 时会以管理员身份这样安装'
    m_failed='安装失败。日志在 /var/log/install.log。'
    m_done='Extra Blocker 已安装，服务正在运行。'
    m_approveIntro="有一件事需要你在${mac_settings}中批准，因为 macOS 不允许安装程序代劳："
    m_approveProfile="关闭浏览器安全 DNS 的描述文件。它在“${mac_general}，${mac_devices}”中。"
    m_appInApps="Extra Blocker App 在“${mac_applications}”中。"
    m_notFound='在 %s 中找不到 extrablocker 和 extrablockerd'
    m_sumsLack='SHA256SUMS 中缺少 %s'
    m_noSumsFile='来自 %s 的软件包没有 SHA256SUMS，已停止。'
    m_unchecked='注意：%s 中没有 SHA256SUMS，不会检查这些程序。'
    m_sudo='安装需要管理员。sudo 会询问密码。'
    m_notAdminHint='如果你的账户不是管理员：%s'
}
texts_zh_Hant() { # Chinese, traditional
    m_cpu='未知處理器：%s'
    m_os='這個指令碼適用於 macOS 和 Linux。在 Windows 上請用 install.ps1'
    m_fromNeeds='--from 需要一個資料夾'
    m_langNeeds='--lang 需要一種語言，例如 --lang de'
    m_yesno='[y/N]'
    m_yes='y 是'
    m_adminName='管理員的名稱：'
    m_noAccount='沒有名為 %s 的帳號。'
    m_notAdmin='%s 不是這台電腦的管理員。'
    m_password='%s 的密碼：'
    m_loginFailed='無法以 %s 身份登入。密碼錯誤？'
    m_fetchFrom='正在從 %s 下載 Extra Blocker'
    m_noSums='無法從 %s 下載 SHA256SUMS'
    m_noPackage='%s 上的 SHA256SUMS 中沒有適用於 %s 的套件'
    m_macTitle='適用於 macOS 的 Extra Blocker %s'
    m_macPrograms="程式 extrablocker 和 extrablockerd 放在 /usr/local/bin，App 放在「${mac_applications}」中。"
    m_macService='服務會成為電腦的 DNS，但只在通過健康檢查之後。舊的 DNS 設定會先儲存起來。'
    m_macProfile='會打開一個關閉瀏覽器安全 DNS 的描述檔，等你批准。'
    m_recovery='如果出了問題，這個指令會立即交還 DNS：'
    m_askInstall='安裝 Extra Blocker %s？'
    m_cancelled='已取消，沒有任何改動。'
    m_needAdmin='你的帳號不是管理員，所以需要一位管理員的名稱和密碼。'
    m_fetching='正在下載 %s'
    m_badSum='%s 與 SHA256SUMS 不符，已停止。'
    m_planOK='套件相符。不加 --plan 時會以管理員身份這樣安裝'
    m_failed='安裝失敗。記錄檔在 /var/log/install.log。'
    m_done='Extra Blocker 已安裝，服務正在執行。'
    m_approveIntro="有一件事需要你在${mac_settings}中批准，因為 macOS 不允許安裝程式代勞："
    m_approveProfile="關閉瀏覽器安全 DNS 的描述檔。它在「${mac_general}，${mac_devices}」中。"
    m_appInApps="Extra Blocker App 在「${mac_applications}」中。"
    m_notFound='在 %s 中找不到 extrablocker 和 extrablockerd'
    m_sumsLack='SHA256SUMS 中缺少 %s'
    m_noSumsFile='來自 %s 的套件沒有 SHA256SUMS，已停止。'
    m_unchecked='注意：%s 中沒有 SHA256SUMS，不會檢查這些程式。'
    m_sudo='安裝需要管理員。sudo 會詢問密碼。'
    m_notAdminHint='如果你的帳號不是管理員：%s'
}
texts_es() { # Spanish
    m_cpu='Procesador desconocido: %s'
    m_os='Este script es para macOS y Linux. En Windows, usa install.ps1'
    m_fromNeeds='--from necesita una carpeta'
    m_langNeeds='--lang necesita un idioma, por ejemplo --lang de'
    m_yesno='[s/N]'
    m_yes='s sí si'
    m_adminName='Nombre de un administrador: '
    m_noAccount='No hay ninguna cuenta llamada %s.'
    m_notAdmin='%s no es administrador en este ordenador.'
    m_password='Contraseña de %s: '
    m_loginFailed='No se pudo iniciar sesión como %s. ¿Contraseña incorrecta?'
    m_fetchFrom='Descargando Extra Blocker de %s'
    m_noSums='No se pudo descargar SHA256SUMS de %s'
    m_noPackage='SHA256SUMS en %s no tiene paquete para %s'
    m_macTitle='Extra Blocker %s para macOS'
    m_macPrograms="Los programas extrablocker y extrablockerd van a /usr/local/bin, y la app a ${mac_applications}."
    m_macService='El servicio pasa a ser el DNS del ordenador, pero solo después de responder a una comprobación de salud. Los ajustes de DNS anteriores se guardan antes.'
    m_macProfile='Se abre para tu aprobación un perfil que desactiva el DNS seguro en los navegadores.'
    m_recovery='Si algo sale mal, este comando devuelve el DNS enseguida:'
    m_askInstall='¿Instalar Extra Blocker %s?'
    m_cancelled='Cancelado, no se cambió nada.'
    m_needAdmin='Tu cuenta no es de administrador, así que hacen falta el nombre y la contraseña de un administrador.'
    m_fetching='Descargando %s'
    m_badSum='%s no coincide con SHA256SUMS, se detiene.'
    m_planOK='El paquete coincide. Sin --plan se instala como administrador con'
    m_failed='La instalación falló. El registro está en /var/log/install.log.'
    m_done='Extra Blocker está instalado y el servicio funciona.'
    m_approveIntro="Una cosa necesita tu aprobación en ${mac_settings}, porque macOS no deja que un instalador la haga:"
    m_approveProfile="El perfil que desactiva el DNS seguro en los navegadores. Está en ${mac_general}, ${mac_devices}."
    m_appInApps="La app Extra Blocker está en ${mac_applications}."
    m_notFound='No se encuentran extrablocker y extrablockerd en %s'
    m_sumsLack='A SHA256SUMS le falta %s'
    m_noSumsFile='El paquete de %s no tiene SHA256SUMS, se detiene.'
    m_unchecked='Nota: no hay SHA256SUMS en %s, los programas no se comprueban.'
    m_sudo='La instalación necesita un administrador. sudo pide la contraseña.'
    m_notAdminHint='Si tu cuenta no es de administrador: %s'
}
texts_fr() { # French
    m_cpu='Processeur inconnu : %s'
    m_os='Ce script est pour macOS et Linux. Sous Windows, utilisez install.ps1'
    m_fromNeeds='--from demande un dossier'
    m_langNeeds='--lang demande une langue, par exemple --lang de'
    m_yesno='[o/N]'
    m_yes='o oui'
    m_adminName='Nom d’un administrateur : '
    m_noAccount='Aucun compte ne s’appelle %s.'
    m_notAdmin='%s n’est pas administrateur sur cet ordinateur.'
    m_password='Mot de passe de %s : '
    m_loginFailed='Impossible de se connecter en tant que %s. Mauvais mot de passe ?'
    m_fetchFrom='Téléchargement d’Extra Blocker depuis %s'
    m_noSums='Impossible de télécharger SHA256SUMS depuis %s'
    m_noPackage='SHA256SUMS sur %s n’a pas de paquet pour %s'
    m_macTitle='Extra Blocker %s pour macOS'
    m_macPrograms="Les programmes extrablocker et extrablockerd vont dans /usr/local/bin, et l’app dans ${mac_applications}."
    m_macService='Le service devient le DNS de l’ordinateur, mais seulement après avoir répondu à un contrôle de santé. Les anciens réglages DNS sont sauvegardés avant.'
    m_macProfile='Un profil qui désactive le DNS sécurisé dans les navigateurs s’ouvre pour votre accord.'
    m_recovery='Si quelque chose tourne mal, cette commande rend le DNS tout de suite :'
    m_askInstall='Installer Extra Blocker %s ?'
    m_cancelled='Annulé, rien n’a changé.'
    m_needAdmin='Votre compte n’est pas administrateur, il faut donc le nom et le mot de passe d’un administrateur.'
    m_fetching='Téléchargement de %s'
    m_badSum='%s ne correspond pas à SHA256SUMS, arrêt.'
    m_planOK='Le paquet correspond. Sans --plan il est installé en administrateur avec'
    m_failed='L’installation a échoué. Le journal est dans /var/log/install.log.'
    m_done='Extra Blocker est installé et le service tourne.'
    m_approveIntro="Une chose demande votre accord dans ${mac_settings}, car macOS ne laisse aucun installateur la faire :"
    m_approveProfile="Le profil qui désactive le DNS sécurisé dans les navigateurs. Il est sous ${mac_general}, ${mac_devices}."
    m_appInApps="L’app Extra Blocker est dans ${mac_applications}."
    m_notFound='extrablocker et extrablockerd sont introuvables dans %s'
    m_sumsLack='Il manque %s dans SHA256SUMS'
    m_noSumsFile='Le paquet de %s n’a pas de SHA256SUMS, arrêt.'
    m_unchecked='Remarque : pas de SHA256SUMS dans %s, les programmes ne sont pas vérifiés.'
    m_sudo='L’installation demande un administrateur. sudo demande le mot de passe.'
    m_notAdminHint='Si votre compte n’est pas administrateur : %s'
}
texts_pt() { # Portuguese
    m_cpu='Processador desconhecido: %s'
    m_os='Este script é para macOS e Linux. No Windows, use install.ps1'
    m_fromNeeds='--from precisa de uma pasta'
    m_langNeeds='--lang precisa de um idioma, por exemplo --lang de'
    m_yesno='[s/N]'
    m_yes='s sim'
    m_adminName='Nome de um administrador: '
    m_noAccount='Não existe nenhuma conta chamada %s.'
    m_notAdmin='%s não é administrador neste computador.'
    m_password='Senha de %s: '
    m_loginFailed='Não foi possível entrar como %s. Senha errada?'
    m_fetchFrom='Baixando o Extra Blocker de %s'
    m_noSums='Não foi possível baixar SHA256SUMS de %s'
    m_noPackage='SHA256SUMS em %s não tem pacote para %s'
    m_macTitle='Extra Blocker %s para macOS'
    m_macPrograms="Os programas extrablocker e extrablockerd vão para /usr/local/bin, e o app para ${mac_applications}."
    m_macService='O serviço vira o DNS do computador, mas só depois de responder a uma verificação de saúde. Os ajustes de DNS antigos são salvos antes.'
    m_macProfile='Um perfil que desliga o DNS seguro nos navegadores abre para a sua aprovação.'
    m_recovery='Se algo der errado, este comando devolve o DNS na hora:'
    m_askInstall='Instalar o Extra Blocker %s?'
    m_cancelled='Cancelado, nada mudou.'
    m_needAdmin='Sua conta não é de administrador, então são necessários o nome e a senha de um administrador.'
    m_fetching='Baixando %s'
    m_badSum='%s não confere com SHA256SUMS, parando.'
    m_planOK='O pacote confere. Sem --plan ele é instalado como administrador com'
    m_failed='A instalação falhou. O registro está em /var/log/install.log.'
    m_done='O Extra Blocker está instalado e o serviço está rodando.'
    m_approveIntro="Uma coisa precisa da sua aprovação nos ${mac_settings}, porque o macOS não deixa um instalador fazê-la:"
    m_approveProfile="O perfil que desliga o DNS seguro nos navegadores. Ele fica em ${mac_general}, ${mac_devices}."
    m_appInApps="O app Extra Blocker fica em ${mac_applications}."
    m_notFound='Não foi possível encontrar extrablocker e extrablockerd em %s'
    m_sumsLack='Falta %s no SHA256SUMS'
    m_noSumsFile='O pacote de %s não tem SHA256SUMS, parando.'
    m_unchecked='Observação: não há SHA256SUMS em %s, os programas não são verificados.'
    m_sudo='A instalação precisa de um administrador. O sudo pede a senha.'
    m_notAdminHint='Se a sua conta não for de administrador: %s'
}
texts_de() { # German
    m_cpu='Unbekannter Prozessor: %s'
    m_os='Dieses Skript ist für macOS und Linux. Unter Windows nimm install.ps1'
    m_fromNeeds='--from braucht einen Ordner'
    m_langNeeds='--lang braucht eine Sprache, zum Beispiel --lang de'
    m_yesno='[j/N]'
    m_yes='j ja'
    m_adminName='Name eines Administrators: '
    m_noAccount='Es gibt kein Konto namens %s.'
    m_notAdmin='%s ist auf diesem Computer kein Administrator.'
    m_password='Passwort für %s: '
    m_loginFailed='Anmeldung als %s fehlgeschlagen. Falsches Passwort?'
    m_fetchFrom='Extra Blocker wird von %s geladen'
    m_noSums='SHA256SUMS ließ sich nicht von %s laden'
    m_noPackage='SHA256SUMS bei %s hat kein Paket für %s'
    m_macTitle='Extra Blocker %s für macOS'
    m_macPrograms="Die Programme extrablocker und extrablockerd kommen nach /usr/local/bin und die App in ${mac_applications}."
    m_macService='Der Dienst wird das DNS des Computers, aber erst, wenn er auf eine Gesundheitsprüfung geantwortet hat. Die alten DNS-Einstellungen werden vorher gesichert.'
    m_macProfile='Ein Profil, das sicheres DNS in den Browsern ausschaltet, öffnet sich zu deiner Zustimmung.'
    m_recovery='Wenn etwas schiefgeht, gibt dieser Befehl das DNS sofort zurück:'
    m_askInstall='Extra Blocker %s installieren?'
    m_cancelled='Abgebrochen, nichts wurde geändert.'
    m_needAdmin='Dein Konto ist kein Administrator, also braucht es Namen und Passwort eines Administrators.'
    m_fetching='%s wird geladen'
    m_badSum='%s passt nicht zu SHA256SUMS, Abbruch.'
    m_planOK='Das Paket passt. Ohne --plan wird es als Administrator installiert mit'
    m_failed='Die Installation ist fehlgeschlagen. Das Protokoll liegt in /var/log/install.log.'
    m_done='Extra Blocker ist installiert und der Dienst läuft.'
    m_approveIntro="Eine Sache braucht deine Zustimmung in den ${mac_settings}, weil macOS sie keinem Installationsprogramm erlaubt:"
    m_approveProfile="Das Profil, das sicheres DNS in den Browsern ausschaltet. Es liegt unter ${mac_general}, ${mac_devices}."
    m_appInApps="Die App Extra Blocker liegt in ${mac_applications}."
    m_notFound='extrablocker und extrablockerd sind nicht in %s'
    m_sumsLack='In SHA256SUMS fehlt %s'
    m_noSumsFile='Das Paket von %s hat keine SHA256SUMS, Abbruch.'
    m_unchecked='Hinweis: keine SHA256SUMS in %s, die Programme werden nicht geprüft.'
    m_sudo='Die Installation braucht einen Administrator. sudo fragt nach dem Passwort.'
    m_notAdminHint='Wenn dein Konto kein Administrator ist: %s'
}
texts_ja() { # Japanese
    m_cpu='不明なプロセッサ: %s'
    m_os='このスクリプトは macOS と Linux 用です。Windows では install.ps1 を使ってください'
    m_fromNeeds='--from にはフォルダが必要です'
    m_langNeeds='--lang には言語が必要です。たとえば --lang de'
    m_yesno='[y/N]'
    m_yes='y はい'
    m_adminName='管理者の名前: '
    m_noAccount='%s というアカウントはありません。'
    m_notAdmin='%s はこのコンピュータの管理者ではありません。'
    m_password='%s のパスワード: '
    m_loginFailed='%s としてログインできませんでした。パスワードが違いますか？'
    m_fetchFrom='%s から Extra Blocker をダウンロードしています'
    m_noSums='%s から SHA256SUMS をダウンロードできませんでした'
    m_noPackage='%s の SHA256SUMS に %s 用のパッケージがありません'
    m_macTitle='macOS 用 Extra Blocker %s'
    m_macPrograms="プログラム extrablocker と extrablockerd は /usr/local/bin に、アプリは「${mac_applications}」に入ります。"
    m_macService='サービスがコンピュータの DNS になりますが、ヘルスチェックに答えてからです。古い DNS 設定は先に保存されます。'
    m_macProfile='ブラウザのセキュア DNS をオフにするプロファイルが、承認のために開きます。'
    m_recovery='問題が起きたら、このコマンドですぐに DNS が元に戻ります:'
    m_askInstall='Extra Blocker %s をインストールしますか？'
    m_cancelled='取り消しました。何も変わっていません。'
    m_needAdmin='あなたのアカウントは管理者ではないため、管理者の名前とパスワードが必要です。'
    m_fetching='%s をダウンロードしています'
    m_badSum='%s は SHA256SUMS と一致しません。中止します。'
    m_planOK='パッケージは一致しています。--plan なしでは次のように管理者としてインストールされます'
    m_failed='インストールに失敗しました。ログは /var/log/install.log にあります。'
    m_done='Extra Blocker をインストールし、サービスが動いています。'
    m_approveIntro="macOS はインストーラにさせないため、一つのことを${mac_settings}であなたが承認する必要があります:"
    m_approveProfile="ブラウザのセキュア DNS をオフにするプロファイル。「${mac_general}」の「${mac_devices}」にあります。"
    m_appInApps="Extra Blocker アプリは「${mac_applications}」にあります。"
    m_notFound='%s に extrablocker と extrablockerd が見つかりません'
    m_sumsLack='SHA256SUMS に %s がありません'
    m_noSumsFile='%s からのパッケージに SHA256SUMS がありません。中止します。'
    m_unchecked='注意: %s に SHA256SUMS がないため、プログラムは確認されません。'
    m_sudo='インストールには管理者が必要です。sudo がパスワードを尋ねます。'
    m_notAdminHint='アカウントが管理者でない場合: %s'
}
texts_sv() { # Swedish
    m_cpu='Okänd processor: %s'
    m_os='Det här skriptet gäller macOS och Linux. På Windows: install.ps1'
    m_fromNeeds='--from behöver en mapp'
    m_langNeeds='--lang behöver ett språk, till exempel --lang de'
    m_yesno='[j/N]'
    m_yes='j ja'
    m_adminName='Användarnamn för en administratör: '
    m_noAccount='Det finns inget konto som heter %s.'
    m_notAdmin='%s är inte administratör på den här datorn.'
    m_password='Lösenord för %s: '
    m_loginFailed='Det gick inte att logga in som %s. Fel lösenord?'
    m_fetchFrom='Hämtar Extra Blocker från %s'
    m_noSums='Kunde inte hämta SHA256SUMS från %s'
    m_noPackage='SHA256SUMS hos %s har inget paket för %s'
    m_macTitle='Extra Blocker %s för macOS'
    m_macPrograms="Programmen extrablocker och extrablockerd läggs i /usr/local/bin och appen i ${mac_applications}."
    m_macService='Tjänsten blir datorns DNS, men först när den har svarat på en hälsokontroll. De gamla DNS-inställningarna sparas innan.'
    m_macProfile='En profil som stänger av säker DNS i webbläsarna öppnas för ditt godkännande.'
    m_recovery='Om något går fel ger det här kommandot tillbaka DNS direkt:'
    m_askInstall='Installera Extra Blocker %s?'
    m_cancelled='Avbrutet, inget har ändrats.'
    m_needAdmin='Ditt konto är inte administratör, så det behövs en administratörs användarnamn och lösenord.'
    m_fetching='Hämtar %s'
    m_badSum='%s stämmer inte med SHA256SUMS, avbryter.'
    m_planOK='Paketet stämmer. Utan --plan installeras det som administratör med'
    m_failed='Installationen misslyckades. Loggen finns i /var/log/install.log.'
    m_done='Extra Blocker är installerat och tjänsten är igång.'
    m_approveIntro="En sak kräver ditt godkännande i ${mac_settings}, eftersom macOS inte låter ett installationsprogram göra den:"
    m_approveProfile="Profilen som stänger av säker DNS i webbläsarna. Den finns under ${mac_general}, ${mac_devices}."
    m_appInApps="Appen Extra Blocker finns i ${mac_applications}."
    m_notFound='Hittar inte extrablocker och extrablockerd i %s'
    m_sumsLack='SHA256SUMS saknar %s'
    m_noSumsFile='Paketet från %s har ingen SHA256SUMS, avbryter.'
    m_unchecked='Obs: ingen SHA256SUMS i %s, programmen kontrolleras inte.'
    m_sudo='Installationen kräver en administratör. sudo frågar efter lösenordet.'
    m_notAdminHint='Om ditt konto inte är administratör: %s'
}
texts_en
case "$lang" in
    zh) texts_zh ;;
    zh-Hant) texts_zh_Hant ;;
    es) texts_es ;;
    fr) texts_fr ;;
    pt) texts_pt ;;
    de) texts_de ;;
    ja) texts_ja ;;
    sv) texts_sv ;;
esac

# say prints a text with its %s filled in, and a newline.
say() {
    fmt=$1
    shift
    # shellcheck disable=SC2059
    printf "$fmt\n" "$@"
}

# bullet prints a text as a point of a list.
bullet() { printf '  • %s\n' "$1"; }

# recovery prints the command that gives the DNS back, the way this account can run it.
# sudo refuses an account that is not an administrator.
recovery() {
    say "$m_recovery"
    if [ "$how" = other ]; then
        echo "  su ${admin:-<admin>} -c 'sudo extrablocker stop'"
    else
        echo "  sudo extrablocker stop"
    fi
}

# quit_app ends the app if it is open. That one is the version before, and opening the
# app would only bring it forward. Its Quit only closes the window.
quit_app() { # the program
    pkill -f "^$1( |\$)" || return 0
    for _ in 1 2 3 4 5 6 7 8 9 10; do
        pgrep -f "^$1( |\$)" >/dev/null || return 0
        sleep 0.5
    done
}

os=$(uname -s | tr '[:upper:]' '[:lower:]')
case "$(uname -m)" in
    x86_64 | amd64) arch=amd64 ;;
    arm64 | aarch64) arch=arm64 ;;
    *) say "$m_cpu" "$(uname -m)" >&2; exit 1 ;;
esac
case "$os" in
    darwin | linux) ;;
    *) say "$m_os" >&2; exit 1 ;;
esac

from=""
pass=""
plan=no
yes=no
how=""
admin=""
password=""
while [ $# -gt 0 ]; do
    case "$1" in
        --from)
            if [ $# -lt 2 ]; then say "$m_fromNeeds" >&2; exit 1; fi
            from="$2"; shift 2; continue ;;
        --lang)
            if [ $# -lt 2 ]; then say "$m_langNeeds" >&2; exit 1; fi
            shift 2; continue ;;
        --lang=*) shift; continue ;;
        --plan) plan=yes ;;
        --yes) yes=yes ;;
    esac
    pass="$pass $1"
    shift
done

# Run from a file (sh install.sh) or through a pipe (curl ... | sh)?
self=""
case "$0" in
    *install.sh) if [ -f "$0" ]; then self="$(cd "$(dirname "$0")" && pwd)/$(basename "$0")"; fi ;;
esac

# The questions need the keyboard even when this script came through a pipe. With no
# terminal at all every question is answered no, unless --yes.
if [ -t 0 ]; then
    tty=/dev/stdin
elif (exec </dev/tty) 2>/dev/null; then
    tty=/dev/tty
else
    tty=/dev/null
fi

has_programs() {
    { [ -f "$1/extrablocker-$os-$arch" ] || [ -f "$1/extrablocker" ]; } &&
        { [ -f "$1/extrablockerd-$os-$arch" ] || [ -f "$1/extrablockerd" ]; }
}

sha_check() { # the lines on stdin, checked inside the folder $1
    if command -v sha256sum >/dev/null 2>&1; then
        (cd "$1" && sha256sum -c -)
    else
        (cd "$1" && shasum -a 256 -c -)
    fi
}

# ask asks a yes or no question. The language's own words for yes count, and so do
# y and yes.
ask() {
    if [ "$yes" = yes ]; then return 0; fi
    printf '%s %s ' "$1" "$m_yesno"
    answer=""
    read -r answer <"$tty" || answer=""
    answer=$(printf '%s' "$answer" | tr '[:upper:]' '[:lower:]')
    for word in $m_yes y yes; do
        if [ "$answer" = "$word" ]; then return 0; fi
    done
    return 1
}

# An AppleScript string with the text in $1.
as_string() {
    printf '"%s"' "$(printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g')"
}

# The AppleScript that runs its arguments as root with $admin's name and password.
admin_script() {
    printf '%s\n' \
        'on run argv' \
        '    set cmd to ""' \
        '    repeat with a in argv' \
        '        set cmd to cmd & quoted form of (a as text) & " "' \
        '    end repeat' \
        "    do shell script cmd user name $(as_string "$admin") password $(as_string "$password") with administrator privileges without altering line endings" \
        'end run'
}

# Runs a command as root with an administrator's name and password, through macOS's
# own authorization. The password only passes through pipes, never a file or a
# command line that others could read.
as_admin() {
    admin_script | /usr/bin/osascript - "$@"
}

# For an account that is not an administrator: asks for an administrator's name and
# then the password, and checks them before anything is fetched.
ask_admin() {
    tries=0
    while :; do
        printf '%s' "$m_adminName"
        admin=""
        IFS= read -r admin <"$tty" || admin=""
        if [ -z "$admin" ]; then return 1; fi
        if ! id "$admin" >/dev/null 2>&1; then
            say "$m_noAccount" "$admin"
        elif ! id -Gn "$admin" | tr ' ' '\n' | grep -qx admin; then
            say "$m_notAdmin" "$admin"
        else
            break
        fi
        tries=$((tries + 1))
        if [ "$tries" -ge 3 ]; then return 1; fi
    done
    tries=0
    while :; do
        # shellcheck disable=SC2059
        printf "$m_password" "$admin"
        password=""
        stty -echo <"$tty" 2>/dev/null || true
        IFS= read -r password <"$tty" || password=""
        stty echo <"$tty" 2>/dev/null || true
        echo
        if [ -z "$password" ]; then return 1; fi
        if as_admin /usr/bin/true >/dev/null 2>&1; then return 0; fi
        say "$m_loginFailed" "$admin"
        tries=$((tries + 1))
        if [ "$tries" -ge 3 ]; then return 1; fi
    done
}

url=""
if [ -z "$from" ]; then
    if [ -n "${EXTRABLOCKER_URL:-}" ]; then
        url=${EXTRABLOCKER_URL%/}
    elif [ -n "$self" ] && has_programs "$(dirname "$self")"; then
        from=$(dirname "$self")
    else
        url=$release_url
    fi
fi

# The same line again, for an administrator's account.
web_line() {
    l="curl -fsSL $script_url |"
    if [ "$url" != "$release_url" ]; then l="$l EXTRABLOCKER_URL=$url"; fi
    l="$l sh"
    flags="$pass"
    if [ "$lang_given" = yes ]; then flags="$flags --lang $lang"; fi
    if [ -n "$flags" ]; then l="$l -s --$flags"; fi
    printf '%s' "$l"
}

if [ -n "$url" ]; then
    work=$(mktemp -d)
    # set -e holds in traps too, so the terminal reset may not stop the cleanup.
    trap 'stty echo <"$tty" 2>/dev/null || true; rm -rf "$work"' EXIT
    trap 'exit 130' INT TERM HUP
    fetch() { # file [progress]
        set -- "$1" "${2:-}" -fsSL
        if [ "$2" = progress ] && [ -t 2 ]; then set -- "$1" "$2" -fL --progress-bar; fi
        case "$url" in
            https://*) curl "$3" ${4:+"$4"} --proto '=https' --tlsv1.2 --retry 2 "$url/$1" -o "$work/$1" ;;
            *) curl "$3" ${4:+"$4"} --retry 2 "$url/$1" -o "$work/$1" ;;
        esac
    }
    say "$m_fetchFrom" "$url"
    if ! fetch SHA256SUMS; then
        say "$m_noSums" "$url" >&2
        exit 1
    fi
    case "$os" in
        darwin) want='macos\.pkg' ;;
        linux) want="linux-$arch\\.tar\\.gz" ;;
    esac
    sum=$(grep -E "^[0-9a-f]{64}  \\*?ExtraBlocker-[0-9][0-9A-Za-z.+_-]*-$want\$" "$work/SHA256SUMS" | head -n 1 || true)
    if [ -z "$sum" ]; then
        say "$m_noPackage" "$url" "$os/$arch" >&2
        exit 1
    fi
    name=${sum##* }
    name=${name#\*}
    version=$(printf '%s\n' "$name" | sed -E 's/^ExtraBlocker-(.*)-(macos\.pkg|linux-[a-z0-9]+\.tar\.gz)$/\1/')

    if [ "$os" = darwin ] && [ "$plan" = no ]; then
        echo
        say "$m_macTitle" "$version"
        echo
        bullet "$m_macPrograms"
        bullet "$m_macService"
        bullet "$m_macProfile"
        echo
        if [ "$(id -u)" -eq 0 ]; then
            how=root
        elif id -Gn | tr ' ' '\n' | grep -qx admin; then
            how=sudo
        else
            how=other
        fi
        # shellcheck disable=SC2059
        if ! ask "$(printf "$m_askInstall" "$version")"; then
            say "$m_cancelled"
            exit 1
        fi
        if [ "$how" = other ]; then
            say "$m_needAdmin"
            if ! ask_admin; then
                say "$m_cancelled"
                exit 1
            fi
        fi
    fi

    say "$m_fetching" "$name"
    fetch "$name" progress
    if ! printf '%s\n' "$sum" | sha_check "$work"; then
        say "$m_badSum" "$name" >&2
        exit 1
    fi

    if [ "$os" = linux ]; then
        tar -xzf "$work/$name" -C "$work"
        from="$work/${name%.tar.gz}"
    else
        set -- /usr/sbin/installer -pkg "$work/$name" -target /
        if [ "$plan" = yes ]; then
            say "$m_planOK"
            echo "  sudo installer -pkg $name -target /"
            exit 0
        fi
        case "$how" in
            root) ok=yes; "$@" || ok=no ;;
            sudo) ok=yes; sudo "$@" || ok=no ;;
            *) ok=yes; as_admin "$@" || ok=no ;;
        esac
        password=""
        if [ "$ok" = no ]; then
            say "$m_failed" >&2
            exit 1
        fi
        echo
        # The app opens with the wizard, which goes through what is left. Only for the
        # person at the screen: not over SSH, and not as root.
        app="/Applications/Extra Blocker.app"
        opens=no
        if [ "$how" != root ] && [ -z "${SSH_CONNECTION:-}" ] && [ -d "$app" ] &&
            [ "$(stat -f %Su /dev/console 2>/dev/null)" = "$(id -un)" ]; then
            opens=yes
        fi
        say "$m_done"
        echo
        if [ "$opens" = no ]; then
            say "$m_approveIntro"
            bullet "$m_approveProfile"
            echo
        fi
        say "$m_appInApps"
        echo
        recovery
        if [ "$opens" = yes ]; then
            quit_app "$app/Contents/MacOS/ExtraBlocker"
            if [ "$lang_given" = yes ]; then set -- --args "--lang=$lang"; else set --; fi
            /usr/bin/open "$app" "$@" || true
        fi
        exit 0
    fi
fi

cli="$from/extrablocker-$os-$arch"
[ -f "$cli" ] || cli="$from/extrablocker"
daemon="$from/extrablockerd-$os-$arch"
[ -f "$daemon" ] || daemon="$from/extrablockerd"
if [ ! -f "$cli" ] || [ ! -f "$daemon" ]; then
    say "$m_notFound" "$from" >&2
    exit 1
fi

# Both programs must be listed and match. A download without SHA256SUMS is refused.
if [ -f "$from/SHA256SUMS" ]; then
    names="$(basename "$cli")|$(basename "$daemon")"
    count=2
    if [ -f "$from/extrablocker-app" ]; then
        names="$names|extrablocker-app"
        count=3
    fi
    lines=$(grep -E "  \\*?($names)\$" "$from/SHA256SUMS" || true)
    if [ "$(printf '%s\n' "$lines" | grep -c .)" -ne "$count" ]; then
        say "$m_sumsLack" "$names" >&2
        exit 1
    fi
    printf '%s\n' "$lines" | sha_check "$from"
elif [ -n "$url" ]; then
    say "$m_noSumsFile" "$url" >&2
    exit 1
else
    say "$m_unchecked" "$from"
fi
chmod +x "$cli" "$daemon"

case " $pass " in
    *" --plan "* | *" --root "*) as_admin=no ;;
    *) as_admin=yes ;;
esac
if [ "$(id -u)" -eq 0 ] || [ "$as_admin" = no ]; then
    # shellcheck disable=SC2086
    "$cli" install --from "$from" --lang "$lang" $pass <"$tty"
    exit
fi
say "$m_sudo"
if [ -n "$self" ] && [ -z "$url" ]; then
    say "$m_notAdminHint" "su <admin> -c 'sudo sh $self --from $from --lang $lang'"
else
    say "$m_notAdminHint" "su <admin> -c '$(web_line)'"
fi
# shellcheck disable=SC2086
sudo "$cli" install --from "$from" --lang "$lang" $pass <"$tty"

# The app shows what is left, on Linux too. Only for the person at the screen, not over SSH.
app=/usr/local/bin/extrablocker-app
if [ "$os" = linux ] && [ -x "$app" ] && [ -z "${SSH_CONNECTION:-}" ] &&
    [ -n "${WAYLAND_DISPLAY:-}${DISPLAY:-}" ]; then
    if command -v pkill >/dev/null 2>&1; then quit_app "$app"; fi
    if [ "$lang_given" = yes ]; then set -- "--lang=$lang"; else set --; fi
    nohup "$app" "$@" >/dev/null 2>&1 &
fi
