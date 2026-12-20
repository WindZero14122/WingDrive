import 'package:flutter_test/flutter_test.dart';
import 'package:wingdrive/mobile_transfer_speed.dart';
import 'package:wingdrive/transfer_speed.dart';

void main() {
  test(
    'personal and family logical progress cannot inflate aggregate speed',
    () {
      final speed = MobileTransferSpeed();
      void sample(int time, int up, int down) => speed.record(
        {
          'UploadBytes': up,
          'DownloadBytes': down,
          'Full': [
            {'Family': '', 'Done': 900000000, 'Upload': true},
            {'Family': 'family-fixture', 'Done': 800000000, 'Upload': false},
          ],
          'Bulk': [
            {'UploadBytes': 6000000},
          ],
        },
        time,
        uploading: true,
        downloading: true,
      );
      sample(0, 1000000, 2000000);
      expect(speed.uploadLabel, '0.00 MB/s');
      sample(1000, 4000000, 2500000);
      expect(speed.uploadLabel, '3.00 MB/s');
      expect(speed.downloadLabel, '0.50 MB/s');
    },
  );

  test('idle, counter regression, legacy and session reset never spike', () {
    final speed = MobileTransferSpeed();
    void sample(int time, Object? up, int down, {bool upload = true}) =>
        speed.record(
          {'UploadBytes': up, 'DownloadBytes': down},
          time,
          uploading: upload,
          downloading: true,
        );
    sample(0, 100, 0);
    sample(1000, 2000100, 1000000);
    expect(speed.uploadLabel, '2.00 MB/s');
    sample(2000, 3000100, 2000000, upload: false);
    expect(speed.uploadLabel, '0.00 MB/s');
    expect(speed.downloadLabel, '1.00 MB/s');
    sample(3000, 50, 100);
    expect(speed.uploadLabel, '0.00 MB/s');
    expect(speed.downloadLabel, '0.00 MB/s');
    sample(4000, 'invalid', 100);
    expect(speed.uploadLabel, unknownTransferSpeed);
    expect(speed.downloadLabel, '0.00 MB/s');
    speed.reset();
    sample(4500, 90000000, 80000000);
    expect(speed.uploadLabel, '0.00 MB/s');
    expect(speed.downloadLabel, '0.00 MB/s');
    speed.record([], 5000, uploading: true, downloading: true);
    expect(speed.uploadLabel, unknownTransferSpeed);
    expect(speed.downloadLabel, unknownTransferSpeed);
  });
}
