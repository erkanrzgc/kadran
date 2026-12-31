; Kadran-Setup.exe (K-173). Yalnız bu kullanıcıya kurar, yönetici izni istemez.
;
; scripts/dist.ts derler ve şunları verir: STAGE (Kadran.exe ile bildirimin
; dizini; komut satırı programı da orada: kadran-cli.exe), OUT, VERSION (metin),
; NUMERIC (dört sayı), SIZE_KB.
;
; Sessiz kurulum (/S) yalnız uygulamayı ve daha önce seçilmiş ekleri kurar;
; ekler /CLI=1|0 ve /DESKTOP=1|0 ile seçilir (K-212).
; Çıktı belirlenimcidir: dosya zamanları yazılmaz (SetDateSave off).
Unicode true
SetCompressor /SOLID lzma
SetDateSave off
RequestExecutionLevel user
ManifestDPIAware true

!include MUI2.nsh
!include LogicLib.nsh
!include FileFunc.nsh
!include Sections.nsh
!include WinVer.nsh
!include x64.nsh

; CLI %LOCALAPPDATA%\Programs\kadran'da (scripts/get-kadran.ps1) ve Windows
; büyük/küçük harf ayırmıyor: "Kadran" aynı dizin olurdu.
!define DIR "KadranDesktop"
!define CLIDIR "$LOCALAPPDATA\Programs\kadran"
!define CLI "${CLIDIR}\kadran.exe"
!define KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\KadranDesktop"
!define EXIT_FAILED 2

Name "Kadran"
OutFile "${OUT}"
InstallDir "$LOCALAPPDATA\Programs\${DIR}"
InstallDirRegKey HKCU "${KEY}" "InstallLocation"
BrandingText "Kadran ${VERSION}"

VIProductVersion "${NUMERIC}"
VIFileVersion "${NUMERIC}"
VIAddVersionKey "ProductName" "Kadran"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "FileDescription" "Kadran Setup"
VIAddVersionKey "CompanyName" "Kadran"
VIAddVersionKey "LegalCopyright" "Copyright 2026 erkanrzgc"

!define MUI_ICON "..\assets\kadran.ico"
!define MUI_UNICON "..\assets\kadran.ico"
!define MUI_WELCOMEFINISHPAGE_BITMAP "..\assets\installer-side.bmp"
!define MUI_WELCOMEPAGE_TITLE "Install Kadran ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "This installs the Kadran desktop app for your Windows account only. It needs no administrator rights.$\r$\n$\r$\nIf Kadran is open, close it first.$\r$\n$\r$\nClick Next to continue."
!define MUI_FINISHPAGE_RUN "$INSTDIR\Kadran.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Run Kadran"
!define MUI_UNCONFIRMPAGE_TEXT_TOP "This removes the Kadran desktop app. Your saved servers, settings and SSH keys stay on this computer."

!define MUI_COMPONENTSPAGE_NODESC
!define MUI_COMPONENTSPAGE_TEXT_TOP "The kadran command lets you use Kadran from a terminal and connects AI assistants to your servers."
!define MUI_DIRECTORYPAGE_TEXT_TOP "Kadran will be installed in this folder. The kadran command always goes to ${CLIDIR}."

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_COMPONENTS
!define MUI_PAGE_CUSTOMFUNCTION_PRE skipWhenInstalled
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; Çalışan bir .exe yazmak için açılamaz. Sessiz kipte soru sorulamaz: hiçbir
; şey değiştirmeden sıfırdan farklı çıkılır. Denetim olmadan NSIS dosyayı
; atlayıp 0 veriyordu (ölçüldü). Kaldırıcı kendini %TEMP%'e kopyalayıp oradan
; koşar ve ilk süreç hep 0 döner: kodu yalnız `_?=<dizin>` ile görülür.
!macro REQUIRE_CLOSED
  ${Do}
    ${IfNot} ${FileExists} "$INSTDIR\Kadran.exe"
      ${Break}
    ${EndIf}
    ClearErrors
    FileOpen $0 "$INSTDIR\Kadran.exe" a
    ${IfNot} ${Errors}
      FileClose $0
      ${Break}
    ${EndIf}
    ${If} ${Silent}
    ${OrIf} ${Cmd} `MessageBox MB_RETRYCANCEL|MB_ICONEXCLAMATION "Kadran is still open. Close it, then click Retry." IDCANCEL`
      SetErrorLevel ${EXIT_FAILED}
      Quit
    ${EndIf}
  ${Loop}
!macroend

!macro FAIL_IF_ERRORS TEXT
  ${If} ${Errors}
    Delete "$INSTDIR\Kadran.exe.new"
    MessageBox MB_OK|MB_ICONSTOP "${TEXT}" /SD IDOK
    SetErrorLevel ${EXIT_FAILED}
    Quit
  ${EndIf}
!macroend

Function .onInit
  ${IfNot} ${RunningX64}
  ${OrIfNot} ${AtLeastWin10}
    MessageBox MB_OK|MB_ICONSTOP "Kadran needs 64-bit Windows 10 or newer." /SD IDOK
    SetErrorLevel ${EXIT_FAILED}
    Quit
  ${EndIf}
  ; /D= ile verilmiş olabilir: kurulum CLI'ın kadran.exe'sini ezerdi.
  ${If} $INSTDIR == "${CLIDIR}"
    MessageBox MB_OK|MB_ICONSTOP "$INSTDIR belongs to the Kadran CLI. Choose another directory." /SD IDOK
    SetErrorLevel ${EXIT_FAILED}
    Quit
  ${EndIf}
  Call chooseExtras
FunctionEnd

; Klasör sayfası: komutun dizini seçilemez (düğme kapanır).
Function .onVerifyInstDir
  ${If} $INSTDIR == "${CLIDIR}"
    Abort
  ${EndIf}
FunctionEnd

; Güncelleme yerinde kalır: başka klasöre kurmak eskisini sahipsiz bırakırdı.
Function skipWhenInstalled
  ReadRegStr $0 HKCU "${KEY}" "InstallLocation"
  ${If} $0 != ""
  ${AndIf} ${FileExists} "$0\Kadran.exe"
    Abort
  ${EndIf}
FunctionEnd

; TARGET.new'i TARGET yapar. Çalışan bir .exe silinemez ama adı değişir: komut
; açıkken de (bir yardımcı onu kullanıyor olabilir) güncellenir. Düşerse eskisi
; yerinde kalır ve hata bayrağı kalkık olur.
!macro SWAP_IN TARGET
  Delete "${TARGET}.old"
  ClearErrors
  ${If} ${FileExists} "${TARGET}"
    Rename "${TARGET}" "${TARGET}.old"
  ${EndIf}
  ${If} ${Errors}
    SetErrors
  ${Else}
    Rename "${TARGET}.new" "${TARGET}"
    ${If} ${Errors}
      Rename "${TARGET}.old" "${TARGET}"
      SetErrors
    ${Else}
      Delete "${TARGET}.old"
      ClearErrors
    ${EndIf}
  ${EndIf}
!macroend

; Kurulumun koyduğu komutu kaldırır. Çalışıyorsa silinemez: yerinde kalır.
!macro REMOVE_CLI
  nsExec::Exec '"${CLI}" path remove'
  Pop $0
  Delete "${CLI}"
  Delete "${CLI}.new"
  Delete "${CLI}.old"
  RMDir "${CLIDIR}"
  ClearErrors
!macroend

Section "Kadran app" SecApp
  SectionIn RO
  !insertmacro REQUIRE_CLOSED

  ; Yeni ikili önce yanına açılır, eskisi adı değiştirilip bekletilir: hangi
  ; adım düşerse düşsün kurulu sürüm yerinde kalır.
  ClearErrors
  SetOutPath "$INSTDIR"
  SetOverwrite try
  File "/oname=Kadran.exe.new" "${STAGE}\Kadran.exe"
  !insertmacro FAIL_IF_ERRORS "Could not write to $INSTDIR. Nothing was changed."
  ${If} ${FileExists} "$INSTDIR\Kadran.exe"
    Delete "$INSTDIR\Kadran.exe.old"
    ClearErrors
    Rename "$INSTDIR\Kadran.exe" "$INSTDIR\Kadran.exe.old"
    !insertmacro FAIL_IF_ERRORS "Could not replace Kadran.exe. The old version is still installed."
  ${EndIf}
  Rename "$INSTDIR\Kadran.exe.new" "$INSTDIR\Kadran.exe"
  ${If} ${Errors}
    Rename "$INSTDIR\Kadran.exe.old" "$INSTDIR\Kadran.exe"
    SetErrors
  ${EndIf}
  !insertmacro FAIL_IF_ERRORS "Could not install Kadran.exe. Run the setup again."
  Delete "$INSTDIR\Kadran.exe.old"
  ClearErrors

  File "${STAGE}\THIRD_PARTY_NOTICES.txt"
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "$SMPROGRAMS\Kadran.lnk" "$INSTDIR\Kadran.exe"

  WriteRegStr HKCU "${KEY}" "DisplayName" "Kadran"
  WriteRegStr HKCU "${KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${KEY}" "Publisher" "Kadran"
  WriteRegStr HKCU "${KEY}" "DisplayIcon" "$INSTDIR\Kadran.exe"
  WriteRegStr HKCU "${KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegStr HKCU "${KEY}" "QuietUninstallString" '"$INSTDIR\Uninstall.exe" /S'
  WriteRegDWORD HKCU "${KEY}" "EstimatedSize" ${SIZE_KB}
  WriteRegDWORD HKCU "${KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${KEY}" "NoRepair" 1
  !insertmacro FAIL_IF_ERRORS "Kadran was copied, but the setup could not finish. Run it again."
SectionEnd

; Kayıttaki "Cli": 1 = kurulum koydu (kaldırırken o kaldırır), 2 = önceden vardı,
; kurulum yalnız güncelledi, 0 = seçilmedi.
Section "kadran command for the terminal" SecCli
  ReadRegDWORD $1 HKCU "${KEY}" "Cli"
  ${If} $1 != 1
    StrCpy $1 1
    ${If} ${FileExists} "${CLI}"
      StrCpy $1 2
    ${EndIf}
  ${EndIf}
  ClearErrors
  SetOutPath "${CLIDIR}"
  File "/oname=kadran.exe.new" "${STAGE}\kadran-cli.exe"
  ${IfNot} ${Errors}
    !insertmacro SWAP_IN "${CLI}"
  ${Else}
    SetErrors
  ${EndIf}
  ${If} ${Errors}
    Delete "${CLI}.new"
    MessageBox MB_OK|MB_ICONEXCLAMATION "Kadran is installed, but the kadran command could not be written to ${CLIDIR}. Close the programs that use it and run the setup again." /SD IDOK
    SetErrorLevel ${EXIT_FAILED}
  ${Else}
    WriteRegDWORD HKCU "${KEY}" "Cli" $1
    nsExec::Exec '"${CLI}" path add'
    Pop $0
    ${If} $0 != 0
      MessageBox MB_OK|MB_ICONEXCLAMATION "The kadran command is installed, but ${CLIDIR} could not be added to your Path. Add it yourself." /SD IDOK
    ${EndIf}
  ${EndIf}
SectionEnd

Section "Desktop shortcut" SecDesktop
  SetOutPath "$INSTDIR"
  CreateShortcut "$DESKTOP\Kadran.lnk" "$INSTDIR\Kadran.exe"
  WriteRegDWORD HKCU "${KEY}" "DesktopShortcut" 1
SectionEnd

; İşareti kaldırılan ek, kurulum koyduysa kaldırılır. Sorulmadan geçen sessiz
; kurulum seçim sayılmaz: sonraki pencere yine sorar.
Section "-Unselected"
  ReadRegDWORD $1 HKCU "${KEY}" "Cli"
  ${IfNot} ${SectionIsSelected} ${SecCli}
    ${If} $1 == 1
      !insertmacro REMOVE_CLI
    ${EndIf}
    ${If} $1 != ""
    ${OrIfNot} ${Silent}
      WriteRegDWORD HKCU "${KEY}" "Cli" 0
    ${EndIf}
  ${EndIf}
  ReadRegDWORD $1 HKCU "${KEY}" "DesktopShortcut"
  ${IfNot} ${SectionIsSelected} ${SecDesktop}
    ${If} $1 == 1
      Delete "$DESKTOP\Kadran.lnk"
    ${EndIf}
    ${If} $1 != ""
    ${OrIfNot} ${Silent}
      WriteRegDWORD HKCU "${KEY}" "DesktopShortcut" 0
    ${EndIf}
  ${EndIf}
  ClearErrors
SectionEnd

; Ekin seçimi: komut satırı, yoksa önceki kurulumun kaydı, yoksa pencerede açık,
; sessizde kapalı (kullanıcıya sorulmadan Path'ine dokunulmaz).
!macro CHOOSE OPTION VALUE SECTION
  ${GetParameters} $0
  ClearErrors
  ${GetOptions} $0 "${OPTION}" $1
  ${If} ${Errors}
    ClearErrors
    ReadRegDWORD $1 HKCU "${KEY}" "${VALUE}"
    ${If} ${Errors}
      StrCpy $1 1
      ${If} ${Silent}
        StrCpy $1 0
      ${EndIf}
    ${EndIf}
  ${EndIf}
  ${If} $1 == 0
    !insertmacro UnselectSection ${SECTION}
  ${EndIf}
  ClearErrors
!macroend

Function chooseExtras
  !insertmacro CHOOSE "/CLI=" "Cli" ${SecCli}
  !insertmacro CHOOSE "/DESKTOP=" "DesktopShortcut" ${SecDesktop}
FunctionEnd

; Yalnız kurulan dosyalar, tek tek. RMDir'in /r'si YOK: dizinde kullanıcının
; bir dosyası varsa dizin kalır.
Section Uninstall
  !insertmacro REQUIRE_CLOSED
  ClearErrors
  Delete "$INSTDIR\Kadran.exe"
  ${If} ${FileExists} "$INSTDIR\Kadran.exe"
    SetErrors
  ${Else}
    ClearErrors
  ${EndIf}
  !insertmacro FAIL_IF_ERRORS "Could not remove Kadran.exe. Nothing was removed."
  Delete "$INSTDIR\Kadran.exe.new"
  Delete "$INSTDIR\Kadran.exe.old"
  Delete "$INSTDIR\THIRD_PARTY_NOTICES.txt"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"
  Delete "$SMPROGRAMS\Kadran.lnk"
  ReadRegDWORD $1 HKCU "${KEY}" "Cli"
  ${If} $1 == 1
    !insertmacro REMOVE_CLI
  ${EndIf}
  ReadRegDWORD $1 HKCU "${KEY}" "DesktopShortcut"
  ${If} $1 == 1
    Delete "$DESKTOP\Kadran.lnk"
  ${EndIf}
  DeleteRegKey HKCU "${KEY}"
SectionEnd
