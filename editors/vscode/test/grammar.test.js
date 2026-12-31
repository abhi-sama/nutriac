'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const { test, before } = require('node:test');
const { Registry, parseRawGrammar, INITIAL } = require('vscode-textmate');
const onig = require('vscode-oniguruma');

let grammar;
before(async () => {
    const wasm = fs.readFileSync(require.resolve('vscode-oniguruma/release/onig.wasm'));
    await onig.loadWASM(wasm.buffer.slice(wasm.byteOffset, wasm.byteOffset + wasm.byteLength));
    const registry = new Registry({
        onigLib: Promise.resolve({
            createOnigScanner: patterns => new onig.OnigScanner(patterns),
            createOnigString: value => new onig.OnigString(value),
        }),
        loadGrammar: async scope => {
            assert.equal(scope, 'source.nutria');
            const file = path.join(__dirname, '../syntaxes/nutria.tmLanguage.json');
            return parseRawGrammar(fs.readFileSync(file, 'utf8'), file);
        },
    });
    grammar = await registry.loadGrammar('source.nutria');
});

function tokenize(source) {
    const lines = source.split(/\r?\n/);
    let stack = INITIAL;
    return lines.map(line => {
        const result = grammar.tokenizeLine(line, stack);
        stack = result.ruleStack;
        return { line, tokens: result.tokens };
    });
}
const sharedFixture = name => fs.readFileSync(path.join(__dirname, '../../fixtures', name), 'utf8');
function scopeAt(row, word, occurrence = 0) {
    let i = -1;
    for (let j = 0; j <= occurrence; j++) i = row.line.indexOf(word, i + 1);
    assert.notEqual(i, -1, row.line);
    const scopes = row.tokens.find(t => t.startIndex <= i && i < t.endIndex)?.scopes || [];
    return scopes;
}
function expect(row, word, scope, occurrence = 0) {
    assert.ok(scopeAt(row, word, occurrence).some(s => s.startsWith(scope)),
        `${word} in ${row.line}: expected ${scope}, got ${scopeAt(row, word, occurrence)}`);
}
function not(row, word, scope, occurrence = 0) {
    assert.ok(!scopeAt(row, word, occurrence).some(s => s.startsWith(scope)),
        `${word} in ${row.line}: unexpectedly ${scopeAt(row, word, occurrence)}`);
}
function find(rows, needle) {
    const row = rows.find(r => r.line.includes(needle));
    assert.ok(row, needle);
    return row;
}
function scopedCount(rows, word, scope) {
    let n = 0;
    for (const row of rows) {
        const re = new RegExp('\\b' + word + '\\b', 'g');
        for (const m of row.line.matchAll(re)) {
            const t = row.tokens.find(t => t.startIndex <= m.index && m.index < t.endIndex);
            if (t?.scopes.some(s => s.startsWith(scope))) n++;
        }
    }
    return n;
}

test('shared syntax fixture keeps contextual words in identifiers', () => {
    const rows = tokenize(sharedFixture('current-syntax.nutria'));
    for (const [word, count] of [['enum', 2], ['record', 1], ['rec', 1], ['test', 1], ['case', 2]]) {
        assert.equal(scopedCount(rows, word, 'keyword.'), count, word);
    }
    expect(find(rows, 'record Job'), 'Job', 'entity.name.type');
    expect(find(rows, 'fun Job::Attempt'), 'Attempt', 'entity.name.function.method');
    expect(find(rows, 'fun Job::Attempt'), '::', 'keyword.operator');
    expect(find(rows, '...job'), '...', 'keyword.operator');
    expect(find(rows, '+= 1'), '+=', 'keyword.operator');
    expect(find(rows, 'attempt := -2..2'), ':=', 'keyword.operator');
    expect(find(rows, 'attempt := -2..2'), '..', 'keyword.operator');
    not(find(rows, 'let case = enum'), 'case', 'keyword.');
    not(find(rows, 'let enum = record'), 'record', 'keyword.');
});
test('shared highlight fixture colors match arms, bits, comments and strings', () => {
    const rows = tokenize(sharedFixture('highlights.nutria'));
    assert.equal(scopedCount(rows, 'case', 'keyword.'), 4);
    assert.equal(scopedCount(rows, 'ok', 'keyword.'), 1);
    assert.equal(scopedCount(rows, 'err', 'keyword.'), 1);
    for (const op of ['~', '<<=', '>>=', '&=', '^=', '|=', '&', '^', '|', '<<', '>>']) {
        expect(find(rows, op), op, 'keyword.operator');
    }
    expect(find(rows, '// case'), 'case', 'comment.');
    expect(find(rows, 'let case'), '😃', 'string.');
    not(find(rows, 'let case'), 'case', 'keyword.');
});
test('grouped and aliased imports, methods, calls, division', () => {
    const rows = tokenize(sharedFixture('highlight-names.nutria'));
    for (const imported of ['io/text', 'collections/list', 'enc/json', 'strconv', 'core/test']) {
        expect(find(rows, imported), imported, 'string.');
    }
    expect(find(rows, 'as txt'), 'txt', 'entity.name.namespace');
    expect(find(rows, 'as j'), 'as', 'keyword.');
    expect(find(rows, 'as j'), 'j', 'entity.name.namespace', 1); // first j is in json
    expect(find(rows, 'Counter::Add'), 'Add', 'entity.name.function.method');
    expect(find(rows, 'let n = double'), 'double', 'entity.name.function');
    expect(find(rows, 'let n = double'), 'Add', 'entity.name.function');
    expect(find(rows, 'quotient = n / 2'), '/', 'keyword.operator');
    not(find(rows, 'quotient = n / 2'), 'quotient', 'entity.name.function');
});
test('current membership, arrow arms and experimental contract syntax', () => {
    const rows = tokenize(`pkg main
record Findings { items: List[Dict[String,Int?]] }
fun Main() {
    let in = [true]
    let index = true
    Println(!index, !in[0], 1 in [1], 2 !in [1], config.in, in[0])
    let f = [1]in[1]
    let g = 2!in[1]
    match 7 {
        case Int(n) if n < 2 -> Println(n)
        case 2 { Println(2) }
        else -> return
    }
    for i := 0..<3 { Println(i) }
    let result = json.TryDecode(json.Parse("{}"), Findings)
}
fun in() { return in[0] }
`);
    const row = find(rows, 'Println(!index');
    const index = row.line.indexOf('1 in [1]') + 2;
    const inTokens = row.tokens.filter(t => t.scopes.includes('keyword.operator.word.nutria'));
    assert.deepEqual(inTokens.map(t => row.line.substring(t.startIndex, t.endIndex)), ['in', '!in']);
    assert.equal(inTokens[0].startIndex, index);
    expect(find(rows, 'let f = [1]in'), 'in', 'keyword.operator.word');
    expect(find(rows, 'let g = 2!in'), '!in', 'keyword.operator.word');
    not(find(rows, 'fun in()'), 'in', 'keyword.operator.word');
    expect(find(rows, 'items:'), 'List', 'storage.type.builtin');
    expect(find(rows, 'items:'), '?', 'keyword.operator');
    expect(find(rows, 'case Int(n)'), '->', 'keyword.operator');
    expect(find(rows, '0..<3'), '..<', 'keyword.operator');
    expect(find(rows, 'json.TryDecode'), 'TryDecode', 'entity.name.function');
});
test('raw multiline strings, escaped double quotes and incomplete edits', () => {
    const rows = tokenize([
        'fun Main() {',
        '    Println("""',
        '    case if record // text',
        '    """ )',
        String.raw`    let s = "a\"b"`,
        '    /* case record',
        '    fun name() */',
        '    Println(s)',
        '}',
    ].join('\n'));
    expect(find(rows, 'case if record'), 'case', 'string.quoted.triple');
    expect(find(rows, 'let s'), '\\"', 'constant.character.escape');
    expect(find(rows, 'fun name'), 'fun', 'comment.block');
    expect(find(rows, 'Println(s)'), 'Println', 'entity.name.function');
    const partial = tokenize('fun Main() {\n    let x = "incomplete\n    return\n}');
    expect(find(partial, 'incomplete'), 'incomplete', 'string.quoted.double');
    expect(find(partial, 'return'), 'return', 'keyword.control');
});
