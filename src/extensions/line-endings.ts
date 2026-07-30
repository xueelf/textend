import { invertedEffects } from '@codemirror/commands';
import {
  type Extension,
  type Line,
  type Transaction,
  EditorState,
  MapMode,
  RangeSet,
  RangeSetBuilder,
  RangeValue,
  StateEffect,
  StateField,
  Text,
} from '@codemirror/state';

type LineEnding = 'LF' | 'CRLF' | 'CR';
type LineEndingStatus = LineEnding | 'Mixed';

interface LineEndingCounts {
  LF: number;
  CRLF: number;
  CR: number;
}

interface LineEndingEntry {
  position: number;
  lineEnding: LineEnding;
}

interface LineEndingState {
  ranges: RangeSet<LineEndingMarker>;
  counts: LineEndingCounts;
  fallback: LineEnding;
}

interface ParsedDocument {
  doc: Text;
  extension: Extension;
}

class LineEndingMarker extends RangeValue {
  override point = true;
  override mapMode = MapMode.TrackAfter;

  constructor(readonly lineEnding: LineEnding) {
    super();
  }
}

const lineEndingMarkers = {
  LF: new LineEndingMarker('LF'),
  CRLF: new LineEndingMarker('CRLF'),
  CR: new LineEndingMarker('CR'),
} as const;

const lineEndingText = {
  LF: '\n',
  CRLF: '\r\n',
  CR: '\r',
} as const;

const addLineEndings = StateEffect.define<readonly LineEndingEntry[]>({
  map(entries, changes) {
    const mappedEntries: LineEndingEntry[] = [];

    for (const entry of entries) {
      const position = changes.mapPos(entry.position, 0, MapMode.TrackAfter);

      if (position !== null) {
        mappedEntries.push({ ...entry, position });
      }
    }
    return mappedEntries.length > 0 ? mappedEntries : undefined;
  },
});

// 拆出原始换行，CodeMirror 文档只保留逻辑行。
function parseData(data: string) {
  const lines: string[] = [];
  const endings: LineEnding[] = [];

  let lineStart = 0;
  let position = 0;

  while (position < data.length) {
    const character = data[position];

    if (character !== '\r' && character !== '\n') {
      position++;
      continue;
    }
    lines.push(data.slice(lineStart, position));

    if (character === '\r' && data[position + 1] === '\n') {
      endings.push('CRLF');
      position += 2;
    } else {
      endings.push(character === '\r' ? 'CR' : 'LF');
      position++;
    }
    lineStart = position;
  }
  lines.push(data.slice(lineStart));

  return {
    doc: Text.of(lines),
    endings,
    fallback: endings[0] ?? 'LF',
  };
}

// 给每个逻辑换行标记原始类型。
function createLineEndingState(
  doc: Text,
  endings: readonly LineEnding[] | null = null,
  fallback: LineEnding = 'LF',
): LineEndingState {
  if (endings && endings.length !== doc.lines - 1) {
    throw new Error('Line ending count does not match document');
  }
  const ranges = new RangeSetBuilder<LineEndingMarker>();
  const counts: LineEndingCounts = { LF: 0, CRLF: 0, CR: 0 };

  for (let lineNumber = 1; lineNumber < doc.lines; lineNumber++) {
    const lineEnding = endings?.[lineNumber - 1] ?? fallback;

    ranges.add(
      doc.line(lineNumber).to,
      doc.line(lineNumber).to,
      lineEndingMarkers[lineEnding],
    );
    counts[lineEnding]++;
  }

  return { ranges: ranges.finish(), counts, fallback };
}

// 读取这一行自己的换行。
function getLineEnding(state: LineEndingState, line: Line): LineEnding {
  const range = state.ranges.iter(line.to);

  if (!range.value || range.from !== line.to) {
    throw new Error(`Missing line ending at position ${line.to}`);
  }
  return range.value.lineEnding;
}

// 新插入的换行沿用插入位置所在行的类型。
function collectInsertedLineEndings(
  transaction: Transaction,
  state: LineEndingState,
) {
  const entries: LineEndingEntry[] = [];

  transaction.changes.iterChanges(
    (oldFrom, _oldTo, newFrom, _newTo, inserted) => {
      if (inserted.lines === 1) {
        return;
      }
      const line = transaction.startState.doc.lineAt(oldFrom);
      const lineEnding =
        line.number === transaction.startState.doc.lines
          ? state.fallback
          : getLineEnding(state, line);
      let position = newFrom;

      for (let lineNumber = 1; lineNumber < inserted.lines; lineNumber++) {
        position += inserted.line(lineNumber).length;
        entries.push({ position, lineEnding });
        position++;
      }
    },
  );

  return entries;
}

// history 需要记住被删除换行的原始类型。
function collectDeletedLineEndings(
  transaction: Transaction,
  state: LineEndingState,
) {
  const entries: LineEndingEntry[] = [];

  transaction.changes.iterChangedRanges((oldFrom, oldTo) => {
    state.ranges.between(oldFrom, oldTo, (position, _to, marker) => {
      const mappedPosition = transaction.changes.mapPos(
        position,
        0,
        MapMode.TrackAfter,
      );

      if (mappedPosition === null) {
        entries.push({ position, lineEnding: marker.lineEnding });
      }
    });
  });
  return entries;
}

// 映射已有 marker，再补上这次编辑创建的换行。
function updateLineEndingState(
  state: LineEndingState,
  transaction: Transaction,
): LineEndingState {
  if (!transaction.docChanged && transaction.effects.length === 0) {
    return state;
  }
  const counts = { ...state.counts };

  for (const entry of collectDeletedLineEndings(transaction, state)) {
    counts[entry.lineEnding]--;
  }
  let ranges = state.ranges.map(transaction.changes);

  for (const effect of transaction.effects) {
    if (!effect.is(addLineEndings)) {
      continue;
    }
    ranges = ranges.update({
      add: effect.value.map(entry =>
        lineEndingMarkers[entry.lineEnding].range(entry.position),
      ),
      sort: true,
    });

    for (const entry of effect.value) {
      counts[entry.lineEnding]++;
    }
  }
  return { ranges, counts, fallback: state.fallback };
}

const lineEndingState = StateField.define<LineEndingState>({
  create: state => createLineEndingState(state.doc),
  update: updateLineEndingState,
  provide: field => [
    EditorState.transactionExtender.of(transaction => {
      if (
        !transaction.docChanged ||
        transaction.effects.some(effect => effect.is(addLineEndings))
      ) {
        return null;
      }
      const entries = collectInsertedLineEndings(
        transaction,
        transaction.startState.field(field),
      );

      return entries.length > 0
        ? { effects: addLineEndings.of(entries) }
        : null;
    }),
    invertedEffects.of(transaction => {
      const entries = collectDeletedLineEndings(
        transaction,
        transaction.startState.field(field),
      );

      return entries.length > 0 ? [addLineEndings.of(entries)] : [];
    }),
  ],
});

/**
 * 逐行保留 LF、CRLF 和 CR。
 */
export const lineEndings = {
  extension: lineEndingState,

  /**
   * 解析原始文本。
   *
   * @param data - 原始文本
   * @param fallback - 没有当前行换行时使用的默认值
   * @returns CodeMirror 文档和初始化扩展
   */
  parse(data: string, fallback: LineEnding | null = null): ParsedDocument {
    const parsed = parseData(data);

    return {
      doc: parsed.doc,
      extension: lineEndingState.init(state =>
        createLineEndingState(
          state.doc,
          parsed.endings,
          fallback ?? parsed.fallback,
        ),
      ),
    };
  },

  /**
   * 还原每一行的原始换行。
   *
   * @param state - EditorState
   * @returns 可直接写入磁盘的文本
   */
  serialize(state: EditorState): string {
    const lineEndingStateValue = state.field(lineEndingState);
    const ranges = lineEndingStateValue.ranges.iter();
    const parts: string[] = [];

    for (let lineNumber = 1; lineNumber <= state.doc.lines; lineNumber++) {
      const line = state.doc.line(lineNumber);

      parts.push(line.text);

      if (lineNumber === state.doc.lines) {
        continue;
      }
      if (!ranges.value || ranges.from !== line.to) {
        throw new Error(`Missing line ending at position ${line.to}`);
      }
      parts.push(lineEndingText[ranges.value.lineEnding]);
      ranges.next();
    }

    return parts.join('');
  },

  /**
   * 汇总整个文档的换行类型。
   *
   * @param state - EditorState
   * @returns 单一换行类型或 Mixed
   */
  getStatus(state: EditorState): LineEndingStatus {
    const value = state.field(lineEndingState);
    const present = (Object.keys(value.counts) as LineEnding[]).filter(
      lineEnding => value.counts[lineEnding] > 0,
    );

    if (present.length === 0) {
      return value.fallback;
    }
    return present.length === 1 ? present[0]! : 'Mixed';
  },

  /**
   * 读取末行新增换行时使用的默认值。
   *
   * @param state - EditorState
   * @returns 文档默认换行
   */
  getFallback(state: EditorState): LineEnding {
    return state.field(lineEndingState).fallback;
  },
};
