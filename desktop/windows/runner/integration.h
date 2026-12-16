#pragma once
#include <windows.h>
#include <string>

namespace integration {
constexpr ULONG_PTR upload_id = 0x57445550;
bool Forward(const std::string& path);
// 0: absent, 1: enabled, -1: conflict or unavailable.
int Setting(HKEY root, const std::wstring& exe, bool startup, int desired = -1);
std::wstring Executable();
}
