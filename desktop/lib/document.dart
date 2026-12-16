import 'package:flutter/foundation.dart';
import 'package:flutter/material.dart';
import 'package:flutter_markdown_plus/flutter_markdown_plus.dart';
import 'package:re_highlight/re_highlight.dart';
import 'package:re_highlight/styles/github.dart';
import 'package:re_highlight/styles/github-dark.dart';
import 'package:re_highlight/languages/bash.dart';
import 'package:re_highlight/languages/c.dart';
import 'package:re_highlight/languages/cpp.dart';
import 'package:re_highlight/languages/csharp.dart';
import 'package:re_highlight/languages/css.dart';
import 'package:re_highlight/languages/dart.dart';
import 'package:re_highlight/languages/go.dart';
import 'package:re_highlight/languages/ini.dart';
import 'package:re_highlight/languages/java.dart';
import 'package:re_highlight/languages/javascript.dart';
import 'package:re_highlight/languages/json.dart';
import 'package:re_highlight/languages/powershell.dart';
import 'package:re_highlight/languages/python.dart';
import 'package:re_highlight/languages/rust.dart';
import 'package:re_highlight/languages/sql.dart';
import 'package:re_highlight/languages/typescript.dart';
import 'package:re_highlight/languages/xml.dart';
import 'package:re_highlight/languages/yaml.dart';

const codeLanguages = {
  'c': 'c',
  'h': 'c',
  'cpp': 'cpp',
  'hpp': 'cpp',
  'cs': 'csharp',
  'dart': 'dart',
  'go': 'go',
  'py': 'python',
  'js': 'javascript',
  'ts': 'typescript',
  'java': 'java',
  'rs': 'rust',
  'html': 'xml',
  'xml': 'xml',
  'json': 'json',
  'yaml': 'yaml',
  'yml': 'yaml',
  'css': 'css',
  'ini': 'ini',
  'sql': 'sql',
  'sh': 'bash',
  'ps1': 'powershell',
};
const markdownExtensions = {'md', 'markdown'};
const _mono = TextStyle(fontFamily: 'Consolas', height: 1.55, fontSize: 15);

TextSpan colorCode((String, String, bool) data) {
  final (source, language, dark) = data;
  final parser = Highlight()
    ..registerLanguages({
      'bash': langBash,
      'c': langC,
      'cpp': langCpp,
      'csharp': langCsharp,
      'css': langCss,
      'dart': langDart,
      'go': langGo,
      'ini': langIni,
      'java': langJava,
      'javascript': langJavascript,
      'json': langJson,
      'powershell': langPowershell,
      'python': langPython,
      'rust': langRust,
      'sql': langSql,
      'typescript': langTypescript,
      'xml': langXml,
      'yaml': langYaml,
    });
  final renderer = TextSpanRenderer(
    _mono,
    dark ? githubDarkTheme : githubTheme,
  );
  parser.highlight(code: source, language: language).render(renderer);
  final span = renderer.span;
  return span != null && span.toPlainText() == source
      ? span
      : TextSpan(text: source);
}

class DocumentView extends StatefulWidget {
  const DocumentView({
    super.key,
    required this.source,
    required this.extension,
    required this.plain,
  });
  final String source, extension;
  final bool plain;
  @override
  State<DocumentView> createState() => _DocumentViewState();
}

class _DocumentViewState extends State<DocumentView> {
  Future<TextSpan>? colored;
  (String, String, bool)? last;
  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final text = widget.source;
    if (!widget.plain && markdownExtensions.contains(widget.extension)) {
      return Center(
        child: ConstrainedBox(
          constraints: const BoxConstraints(maxWidth: 900),
          child: SelectionArea(
            child: Markdown(
              data: text,
              padding: const EdgeInsets.symmetric(horizontal: 24, vertical: 18),
              styleSheet: MarkdownStyleSheet.fromTheme(theme).copyWith(
                p: theme.textTheme.bodyLarge?.copyWith(height: 1.6),
                code: _mono,
                blockSpacing: 14,
                codeblockDecoration: BoxDecoration(
                  color: theme.colorScheme.surfaceContainerLow,
                  borderRadius: BorderRadius.circular(6),
                ),
              ),
              // Cloud documents must never trigger implicit file reads or network fetches.
              imageBuilder: (_, title, alt) => Text(
                '[图片：${alt?.isNotEmpty == true ? alt : title ?? '未加载'}]',
              ),
            ),
          ),
        ),
      );
    }
    final language = codeLanguages[widget.extension];
    final highlight = !widget.plain && language != null && text.length <= 65536;
    if (highlight) {
      final key = (text, language, theme.brightness == Brightness.dark);
      if (last != key) {
        last = key;
        colored = compute(colorCode, key);
      }
    }
    return SelectionArea(
      child: ListView(
        padding: const EdgeInsets.all(18),
        children: [
          if (highlight)
            FutureBuilder<TextSpan>(
              future: colored,
              builder: (_, snapshot) => Text.rich(
                snapshot.data ?? TextSpan(text: text),
                style: _mono,
              ),
            )
          else
            Text(text, style: _mono),
        ],
      ),
    );
  }
}
