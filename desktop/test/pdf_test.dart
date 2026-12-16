import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';
import 'dart:ui' as ui;
import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/pdf.dart';

Uint8List fixture() {
  final pdf = StringBuffer('%PDF-1.4\n');
  final offsets = <int>[];
  void obj(String content) {
    offsets.add(pdf.length);
    pdf.writeln('${offsets.length} 0 obj\n$content\nendobj');
  }

  obj('<< /Type /Catalog /Pages 2 0 R >>');
  obj('<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>');
  for (final n in [5, 6]) {
    obj(
      '<< /Type /Page /Parent 2 0 R /Resources << >> /MediaBox [0 0 200 100] /Contents $n 0 R >>',
    );
  }
  for (final color in ['1 0 0', '0 0 1']) {
    final stream = '$color rg 0 0 200 100 re f\n';
    obj('<< /Length ${stream.length} >>\nstream\n${stream}endstream');
  }
  final xref = pdf.length;
  pdf.writeln('xref\n0 7\n0000000000 65535 f ');
  for (final pos in offsets) {
    pdf.writeln('${pos.toString().padLeft(10, '0')} 00000 n ');
  }
  pdf.writeln('trailer\n<< /Size 7 /Root 1 0 R >>\nstartxref\n$xref\n%%EOF');
  return ascii.encode(pdf.toString());
}

void main() {
  final exe = Platform.environment['WING_PDF_TEST'];
  test(
    'Windows renders both pages and revisits the first without reopening',
    () async {
      final reader = PdfReader();
      addTearDown(reader.close);
      expect(await reader.open(fixture(), executable: exe), 2);
      for (final index in [0, 1, 0]) {
        final raw = await reader.page(index);
        final codec = await ui.instantiateImageCodec(raw, targetWidth: 20);
        final image = (await codec.getNextFrame()).image;
        expect(image.height, 10);
        final data = await image.toByteData();
        expect(data!.getUint32(4 * 110), index == 0 ? 0xff0000ff : 0x0000ffff);
        image.dispose();
        codec.dispose();
      }
    },
    skip: exe == null,
  );
  test('damaged PDF fails without blocking the reader', () async {
    final reader = PdfReader();
    addTearDown(reader.close);
    await expectLater(
      reader.open(ascii.encode('%PDF-bad'), executable: exe),
      throwsA(isA<FormatException>()),
    );
  }, skip: exe == null);
}
