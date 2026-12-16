#include <winrt/Windows.Data.Pdf.h>
#include <winrt/Windows.Foundation.h>
#include <winrt/Windows.Storage.Streams.h>
#include <algorithm>
#include <cmath>
#include <cstdio>
#include <fcntl.h>
#include <io.h>
#include <vector>

using namespace winrt::Windows::Data::Pdf;
using namespace winrt::Windows::Storage::Streams;

// One document per process. All lengths and zero-based page numbers are LE32.
static bool send(uint32_t value) {
  return fwrite(&value, sizeof(value), 1, stdout) == 1 && fflush(stdout) == 0;
}

int main() try {
  _setmode(_fileno(stdin), _O_BINARY);
  _setmode(_fileno(stdout), _O_BINARY);
  winrt::init_apartment();
  uint32_t size;
  if (fread(&size, sizeof(size), 1, stdin) != 1 || !size || size > (32u << 20)) return 1;
  InMemoryRandomAccessStream source;
  {
    std::vector<uint8_t> input(size);
    if (fread(input.data(), 1, size, stdin) != size) return 1;
    DataWriter writer(source.GetOutputStreamAt(0));
    writer.WriteBytes(input);
    if (writer.StoreAsync().get() != size) return 1;
    writer.DetachStream();
  }
  auto doc = PdfDocument::LoadFromStreamAsync(source).get();
  if (!doc.PageCount() || !send(doc.PageCount())) return 1;
  uint32_t index;
  while (fread(&index, sizeof(index), 1, stdin) == 1) {
    if (index >= doc.PageCount()) return 1;
    auto page = doc.GetPage(index);
    auto bounds = page.Size();
    if (!(bounds.Width > 0 && bounds.Height > 0) || !std::isfinite(bounds.Width + bounds.Height)) return 1;
    auto scale = 2400.0 / std::max(bounds.Width, bounds.Height);
    PdfPageRenderOptions options;
    options.DestinationWidth(std::max(1u, static_cast<uint32_t>(bounds.Width * scale)));
    options.DestinationHeight(std::max(1u, static_cast<uint32_t>(bounds.Height * scale)));
    InMemoryRandomAccessStream output;
    page.RenderToStreamAsync(output, options).get();
    page.Close();
    if (!output.Size() || output.Size() > (32u << 20)) return 1;
    auto length = static_cast<uint32_t>(output.Size());
    DataReader reader(output.GetInputStreamAt(0));
    if (reader.LoadAsync(length).get() != length) return 1;
    std::vector<uint8_t> png(length);
    reader.ReadBytes(png);
    if (!send(length) || fwrite(png.data(), 1, length, stdout) != length || fflush(stdout)) return 1;
  }
  return 0;
} catch (...) {
  return 1;
}
