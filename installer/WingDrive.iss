[Setup]
AppId={{D8B76ECB-9059-438A-899A-A19731F8785B}
AppName=WingDrive
AppVersion={#Release}
VersionInfoVersion={#Numeric}
VersionInfoProductVersion={#Numeric}
AppPublisher=WingDrive
DefaultDirName={localappdata}\Programs\WingDrive
DisableDirPage=auto
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.17763
WizardStyle=modern
Compression=lzma2
SolidCompression=yes
SetupIconFile=..\desktop\windows\runner\resources\app_icon.ico
UninstallDisplayIcon={app}\WingDrive.exe
CloseApplications=no
RestartApplications=no
ChangesAssociations=yes
UsePreviousTasks=yes

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"; Flags: unchecked

[Files]
Source: "{#Stage}\*"; DestDir: "{app}"; Flags: recursesubdirs createallsubdirs ignoreversion

[Icons]
Name: "{userprograms}\WingDrive"; Filename: "{app}\WingDrive.exe"; WorkingDir: "{app}"
Name: "{userdesktop}\WingDrive"; Filename: "{app}\WingDrive.exe"; WorkingDir: "{app}"; Tasks: desktopicon

[Messages]
SetupWindowTitle=安装 %1
ButtonBack=上一步(&B)
ButtonNext=下一步(&N)
ButtonInstall=安装(&I)
ButtonFinish=完成(&F)
ButtonCancel=取消
ButtonBrowse=浏览(&B)...
ButtonOK=确定
ButtonYes=是(&Y)
ButtonNo=否(&N)
WizardSelectDir=选择安装目录
SelectDirDesc=将 [name] 安装在哪里？
SelectDirLabel3=[name] 将安装到以下目录，仅供当前用户使用。
SelectDirBrowseLabel=请选择独立的程序目录，不要与便携版共用目录。
WizardSelectTasks=快捷方式
SelectTasksDesc=选择额外的快捷方式
SelectTasksLabel2=安装程序将添加开始菜单快捷方式。也可以选择在桌面创建快捷方式。
WizardReady=准备安装
ReadyLabel1=即将安装 [name]。请先退出正在运行的 WingDrive。
ReadyLabel2a=点击“安装”继续，或返回修改设置。
ReadyLabel2b=点击“安装”继续。
ReadyMemoDir=安装目录：
ReadyMemoTasks=其他任务：
WizardPreparing=正在准备安装
PreparingDesc=正在检查安装环境。
WizardInstalling=正在安装
InstallingLabel=正在安装 [name]，请稍候。
StatusCreateDirs=正在创建目录...
StatusExtractFiles=正在解压文件...
StatusCreateIcons=正在创建快捷方式...
StatusSavingUninstall=正在保存卸载信息...
FinishedHeadingLabel=[name] 安装完成
FinishedLabel=可通过开始菜单启动 [name]。
FinishedLabelNoIcons=[name] 已安装。
ExitSetupTitle=取消安装
ExitSetupMessage=安装尚未完成。确定退出安装程序吗？
ConfirmUninstall=确定卸载 %1 吗？本机的登录、收藏和传输记录将保留。若要清除，请先在客户端退出相应账号。
UninstallAppFullTitle=卸载 %1
WizardUninstalling=正在卸载
UninstallStatusLabel=正在移除 %1，请稍候。
StatusUninstalling=正在卸载 %1...
UninstalledAll=%1 已卸载。

[Code]
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Exe: String;
  Existing, Incoming: Int64;
begin
  Result := '';
  Exe := ExpandConstant('{app}\WingDrive.exe');
  if FileExists(Exe) then begin
    if not FileExists(ExpandConstant('{app}\unins000.dat')) then
      Result := '该目录已有其他副本。请为安装版选择独立目录。'
    else if not GetPackedVersion(Exe, Existing) or not StrToVersion('{#Numeric}', Incoming) then
      Result := '无法确认现有版本，请检查安装目录。'
    else if Existing > Incoming then
      Result := '已安装更高版本，不能直接降级。';
  end;
end;

function MatchesValue(Key, Name, Expected: String): Boolean;
var
  Value: String;
begin
  Result := RegQueryStringValue(HKCU, Key, Name, Value) and (Value = Expected);
end;

procedure RemoveMenu(Kind, Exe: String);
var
  Key: String;
begin
  Key := 'Software\Classes\' + Kind + '\shell\WingDrive.Upload';
  if MatchesValue(Key + '\command', '', Exe + ' --upload "%1"') and
     MatchesValue(Key, 'Icon', Exe) and MatchesValue(Key, '', '上传到 WingDrive') and
     MatchesValue(Key, 'MultiSelectModel', 'Single') then begin
    RegDeleteValue(HKCU, Key + '\command', '');
    RegDeleteKeyIfEmpty(HKCU, Key + '\command');
    RegDeleteValue(HKCU, Key, 'Icon');
    RegDeleteValue(HKCU, Key, 'MultiSelectModel');
    RegDeleteValue(HKCU, Key, '');
    RegDeleteKeyIfEmpty(HKCU, Key);
  end;
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
var
  Exe, Key: String;
begin
  if Step <> usPostUninstall then Exit;
  Exe := ExpandConstant('"{app}\WingDrive.exe"');
  Key := 'Software\Microsoft\Windows\CurrentVersion\Run';
  if MatchesValue(Key, 'WingDrive', Exe) then RegDeleteValue(HKCU, Key, 'WingDrive');
  RemoveMenu('*', Exe);
  RemoveMenu('Directory', Exe);
end;
