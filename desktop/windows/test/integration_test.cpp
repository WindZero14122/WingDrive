#include "../runner/integration.h"
#include <cstdio>

struct TestKey {
  HKEY root;
  std::wstring key;
  ~TestKey() {
    RegCloseKey(root);
    RegDeleteTreeW(HKEY_CURRENT_USER, key.c_str());
  }
};
#define assert(expr) do { if (!(expr)) { printf("Failed line %d\n", __LINE__); return 1; } } while(0)

int main() {
  const auto key = L"Software\\WingDriveTest-" + std::to_wstring(GetCurrentProcessId());
  HKEY root;
  DWORD created;
  if (RegCreateKeyExW(HKEY_CURRENT_USER, key.c_str(), 0, nullptr, REG_OPTION_NON_VOLATILE,
                      KEY_ALL_ACCESS, nullptr, &root, &created) || created != REG_CREATED_NEW_KEY) return 1;
  TestKey cleanup{root,key};
  using integration::Setting;
  const std::wstring path = L"D:\\Test 资料\\WingDrive.exe";
  for (bool startup : {false, true}) {
    assert(Setting(root, path, startup) == 0);
    assert(Setting(root, path, startup, 1) == 1);
    assert(Setting(root, path, startup) == 1);
    assert(Setting(root, L"C:\\other.exe", startup, 0) == -1);
    assert(Setting(root, path, startup) == 1);
    if (!startup) {
      wchar_t command[500];
      DWORD size = sizeof(command);
      assert(!RegGetValueW(root, L"Software\\Classes\\Directory\\shell\\WingDrive.Upload\\command",
                          nullptr, RRF_RT_REG_SZ, nullptr, command, &size));
      assert(L"\"" + path + L"\" --upload \"%1\"" == command);
    }
    assert(Setting(root, path, startup, 0) == 0);
    assert(Setting(root, path, startup) == 0);
  }
  assert(Setting(root, std::wstring(260,L'x'), true, 1) == -1);
  return 0;
}
