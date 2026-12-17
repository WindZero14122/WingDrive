const jobLabels = {
  'queued': '等待中',
  'running': '传输中',
  'paused': '已暂停',
  'pausing': '正在暂停',
  'failed': '失败',
  'conflict': '同名文件待处理',
  'skipped': '已跳过',
  'done': '已完成',
};
bool activeJob(Map j) =>
    const {'queued', 'running', 'pausing'}.contains(j['State']);
bool finishedJob(Map j) => const {'done', 'skipped'}.contains(j['State']);
bool needsAttention(Map j) => const {'failed', 'conflict'}.contains(j['State']);

String sizeText(int n) {
  var v = n.toDouble();
  for (final u in ['B', 'KB', 'MB', 'GB', 'TB']) {
    if (v < 1024 || u == 'TB')
      return '${v.toStringAsFixed(u == 'B' ? 0 : 1)} $u';
    v /= 1024;
  }
  return '';
}
