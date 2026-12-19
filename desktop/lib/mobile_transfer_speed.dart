import 'transfer_speed.dart';

/// Account-wide transfer traffic from the same top-level Delta counters as
/// Windows. Neither logical job completion nor nested bulk rows are sampled.
class MobileTransferSpeed {
  final _upload = TransferSpeedMeter();
  final _download = TransferSpeedMeter();

  String get uploadLabel => formatTransferSpeed(_upload.mbPerSec);
  String get downloadLabel => formatTransferSpeed(_download.mbPerSec);

  void record(
    Object? snapshot,
    int nowMs, {
    required bool uploading,
    required bool downloading,
  }) {
    final data = snapshot is Map ? snapshot : const {};
    _sample(_upload, data, 'UploadBytes', nowMs, uploading);
    _sample(_download, data, 'DownloadBytes', nowMs, downloading);
  }

  void _sample(
    TransferSpeedMeter meter,
    Map data,
    String key,
    int nowMs,
    bool active,
  ) {
    final total = parseCumulativeBytes(data, key);
    if (total == null) {
      meter.reset();
    } else if (!active) {
      // Retain a legitimate idle baseline, never an earlier active speed.
      meter.rebaseline(total, nowMs);
    } else {
      meter.record(total, nowMs);
    }
  }

  void reset() {
    _upload.reset();
    _download.reset();
  }
}
