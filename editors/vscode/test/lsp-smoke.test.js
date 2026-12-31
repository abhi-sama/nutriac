'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const { once } = require('node:events');
const { pathToFileURL, fileURLToPath } = require('node:url');
const { spawn } = require('node:child_process');
const { test } = require('node:test');
const { createMessageConnection, StreamMessageReader, StreamMessageWriter } = require('vscode-jsonrpc/node');
const { fixture, savedMain, depSaved, badMain } = require('./fixture');

const uri = file => pathToFileURL(file).href;
const pause = ms => new Promise(resolve => setTimeout(resolve, ms));

async function until(check, label) {
    for (let n = 0; n < 100; n++) {
        const value = check();
        if (value) return value;
        await pause(50);
    }
    assert.fail('Timed out waiting for ' + label);
}

test('the packaged entry command speaks Nutria LSP and respects unsaved UTF-16 buffers', { timeout: 45000 }, async t => {
    const f = fixture();
    const child = spawn(f.binary, ['--lsp'], { stdio: ['pipe', 'pipe', 'pipe'] });
    let stderr = '';
    child.stderr.on('data', data => { stderr += data.toString(); });
    const exited = once(child, 'exit');
    const connection = createMessageConnection(
        new StreamMessageReader(child.stdout),
        new StreamMessageWriter(child.stdin),
    );
    const diagnostics = [];
    t.after(async () => {
        connection.dispose();
        if (child.exitCode === null && child.signalCode === null) child.kill();
        await exited.catch(() => {});
        f.cleanup();
    });
    connection.onNotification('textDocument/publishDiagnostics', value => diagnostics.push(value));
    connection.listen();
    const result = await connection.sendRequest('initialize', {
        processId: process.pid,
        rootUri: uri(f.project),
        workspaceFolders: [{ uri: uri(f.project), name: 'fixture' }],
        capabilities: { textDocument: { completion: { completionItem: { snippetSupport: true } } } },
    });
    assert.equal(result.capabilities.positionEncoding, 'utf-16');
    assert.equal(result.capabilities.documentFormattingProvider, true);
    assert.equal(result.capabilities.definitionProvider, true);
    await connection.sendNotification('initialized', {});
    const doc = { uri: uri(f.main), languageId: 'nutria', version: 1, text: savedMain };
    await connection.sendNotification('textDocument/didOpen', { textDocument: doc });
    await connection.sendNotification('textDocument/didOpen', {
        textDocument: { uri: uri(f.dep), languageId: 'nutria', version: 1, text: depSaved },
    });
    await connection.sendNotification('textDocument/didChange', {
        textDocument: { uri: doc.uri, version: 2 }, contentChanges: [{ text: badMain }],
    });
    const invalid = await until(() => diagnostics.find(d => d.uri === doc.uri && d.version === 2), 'diagnostics');
    assert.equal(invalid.diagnostics.length, 1);
    assert.equal(invalid.diagnostics[0].code, 'N2001');
    const line = badMain.split('\n')[2];
    assert.equal(invalid.diagnostics[0].range.start.character, line.indexOf('missing'));
    await connection.sendNotification('textDocument/didChange', {
        textDocument: { uri: doc.uri, version: 3 }, contentChanges: [{ text: savedMain }],
    });
    const clear = await until(() => diagnostics.find(d => d.uri === doc.uri && d.version === 3), 'cleared diagnostic');
    assert.deepEqual(clear.diagnostics, []);
    const at = { textDocument: { uri: doc.uri }, position: { line: 2, character: savedMain.split('\n')[2].indexOf('Total') + 1 } };
    const definition = await connection.sendRequest('textDocument/definition', at);
    const location = Array.isArray(definition) ? definition[0] : definition;
    assert.equal(fs.realpathSync(fileURLToPath(location.uri)), f.dep);
    const hover = await connection.sendRequest('textDocument/hover', at);
    assert.match(JSON.stringify(hover), /Total.*Int/);
    const completion = await connection.sendRequest('textDocument/completion', {
        ...at, position: { line: 2, character: savedMain.split('\n')[2].indexOf('Total') },
    });
    assert.ok(completion.items.some(item => item.label === 'Total'), JSON.stringify(completion));
    const format = await connection.sendRequest('textDocument/formatting', {
        textDocument: { uri: doc.uri }, options: { tabSize: 4, insertSpaces: true },
    });
    assert.ok(format.length > 0 && format[0].newText.includes('fun Main() {'));
    assert.equal(fs.readFileSync(f.main, 'utf8'), savedMain);
    assert.equal(fs.readFileSync(f.dep, 'utf8'), depSaved);
    const native = 'pkg main\nimport io/text as txt\nfun Main() { Println("🙂", txt.Contains("a", "b")) }\n';
    await connection.sendNotification('textDocument/didChange', {
        textDocument: { uri: doc.uri, version: 4 }, contentChanges: [{ text: native }],
    });
    const nativeLine = native.split('\n')[2];
    const nativeCompletion = await connection.sendRequest('textDocument/completion', {
        ...at, position: { line: 2, character: nativeLine.indexOf('Contains') },
    });
    const contains = nativeCompletion.items.find(item => item.label === 'Contains');
    assert.equal(contains.detail, 'txt.Contains(s: String, part: String) Bool');
    assert.match(contains.documentation, /txt.Contains\("abc", "b"\)/);
    const help = await connection.sendRequest('textDocument/signatureHelp', {
        ...at, position: { line: 2, character: nativeLine.indexOf('"b"') },
    });
    assert.equal(help.activeParameter, 1);
    assert.equal(help.signatures[0].label, 'txt.Contains(s: String, part: String) Bool');
    await connection.sendRequest('shutdown');
    await connection.sendNotification('exit');
    assert.equal((await exited)[0], 0, stderr);
});
