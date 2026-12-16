#include "integration.h"
#include <shellapi.h>
#include <shlobj.h>
#include <vector>

namespace integration {
std::wstring Executable() {
  wchar_t path[32768];
  DWORD n = GetModuleFileNameW(nullptr, path, ARRAYSIZE(path));
  return n && n < ARRAYSIZE(path) ? std::wstring(path, n) : L"";
}

struct Entry {
  std::wstring key, name, value;
  int Read(HKEY root) const {
    std::vector<wchar_t> data(value.size() + 2);
    DWORD bytes = static_cast<DWORD>(data.size() * sizeof(wchar_t));
    auto status = RegGetValueW(root, key.c_str(), name.c_str(), RRF_RT_REG_SZ,
                               nullptr, data.data(), &bytes);
    if (status == ERROR_FILE_NOT_FOUND || status == ERROR_PATH_NOT_FOUND) return 0;
    return status == ERROR_SUCCESS && bytes == (value.size()+1)*sizeof(wchar_t)
        && value == data.data() ? 1 : -1;
  }
  bool Write(HKEY root, bool enable) const {
    if (Read(root) != (enable ? 0 : 1)) return false;
    if (!enable) return RegDeleteKeyValueW(root, key.c_str(), name.c_str()) == ERROR_SUCCESS;
    return RegSetKeyValueW(root, key.c_str(), name.c_str(), REG_SZ, value.c_str(),
        static_cast<DWORD>((value.size()+1)*sizeof(wchar_t))) == ERROR_SUCCESS;
  }
};

int Setting(HKEY root, const std::wstring& exe, bool startup, int desired) {
  const auto quoted = L"\"" + exe + L"\"";
  if (exe.empty() || (startup && quoted.size() >= 260)) return -1;
  std::vector<Entry> entries;
  if (startup) {
    entries.push_back({L"Software\\Microsoft\\Windows\\CurrentVersion\\Run", L"WingDrive", quoted});
  } else {
    for (auto type : {L"*", L"Directory"}) {
      auto key = std::wstring(L"Software\\Classes\\") + type + L"\\shell\\WingDrive.Upload";
      entries.push_back({key, L"", L"上传到 WingDrive"});
      entries.push_back({key, L"Icon", quoted});
      entries.push_back({key, L"MultiSelectModel", L"Single"});
      entries.push_back({key + L"\\command", L"", quoted + L" --upload \"%1\""});
    }
  }
  int current = entries.front().Read(root);
  for (const auto& e : entries) if (e.Read(root) != current) return -1;
  if (current < 0 || desired < 0 || desired == current) return current;
  size_t done = 0;
  for (; done < entries.size(); ++done) {
    if (!entries[done].Write(root, desired == 1)) break;
  }
  bool success = done == entries.size();
  if (!success) while (done) entries[--done].Write(root, current == 1);
  if (!startup && (success ? desired : current) == 0) {
    for (auto i = entries.rbegin(); i != entries.rend(); ++i) {
      HKEY key;
      if (RegOpenKeyExW(root, i->key.c_str(), 0, KEY_READ, &key) != ERROR_SUCCESS) continue;
      DWORD values = 0;
      auto status = RegQueryInfoKeyW(key, nullptr, nullptr, nullptr, nullptr, nullptr,
                                     nullptr, &values, nullptr, nullptr, nullptr, nullptr);
      RegCloseKey(key);
      if (status == ERROR_SUCCESS && !values) RegDeleteKeyW(root, i->key.c_str());
    }
  }
  if (!startup && root == HKEY_CURRENT_USER) SHChangeNotify(SHCNE_ASSOCCHANGED, SHCNF_IDLIST, nullptr, nullptr);
  return success ? desired : -1;
}

static bool SameUser(HANDLE process) {
  HANDLE token = nullptr, self = nullptr;
  if (!OpenProcessToken(process, TOKEN_QUERY, &token)) return false;
  alignas(TOKEN_USER) BYTE a[sizeof(TOKEN_USER)+SECURITY_MAX_SID_SIZE];
  alignas(TOKEN_USER) BYTE b[sizeof(TOKEN_USER)+SECURITY_MAX_SID_SIZE];
  DWORD n;
  bool same = OpenProcessToken(GetCurrentProcess(), TOKEN_QUERY, &self) &&
      GetTokenInformation(token, TokenUser, a, sizeof(a), &n) &&
      GetTokenInformation(self, TokenUser, b, sizeof(b), &n) &&
      EqualSid(reinterpret_cast<TOKEN_USER*>(a)->User.Sid, reinterpret_cast<TOKEN_USER*>(b)->User.Sid);
  if (self) CloseHandle(self);
  CloseHandle(token);
  return same;
}

bool Forward(const std::string& path) {
  auto exe = Executable();
  HWND window = nullptr;
  while ((window = FindWindowExW(nullptr, window, L"FLUTTER_RUNNER_WIN32_WINDOW", nullptr))) {
    DWORD pid = 0;
    GetWindowThreadProcessId(window, &pid);
    HANDLE process = OpenProcess(PROCESS_QUERY_LIMITED_INFORMATION, FALSE, pid);
    if (!process) continue;
    wchar_t image[32768];
    DWORD n = ARRAYSIZE(image);
    bool match = QueryFullProcessImageNameW(process, 0, image, &n) &&
                 exe == image && SameUser(process);
    CloseHandle(process);
    if (!match) continue;
    AllowSetForegroundWindow(pid);
    COPYDATASTRUCT packet{upload_id, static_cast<DWORD>(path.size()), const_cast<char*>(path.data())};
    DWORD_PTR result = 0;
    if (!SendMessageTimeoutW(window, WM_COPYDATA, 0, reinterpret_cast<LPARAM>(&packet),
          SMTO_ABORTIFHUNG | SMTO_BLOCK, 4000, &result) || !result) {
      MessageBoxW(nullptr, L"客户端暂时无法接收，请稍后重试。", L"WingDrive", MB_ICONWARNING);
    }
    return true;
  }
  return false;
}
}
