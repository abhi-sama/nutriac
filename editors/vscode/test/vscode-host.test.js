'use strict';

const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vscode = require('vscode');
const { savedMain, depSaved, badMain } = require('./fixture');

async function waitFor(check, message) {
    for (let i = 0; i < 100; i++) {
        const found = check();
        if (found) return found;
        await new Promise(resolve => setTimeout(resolve, 100));
    }
    assert.fail(message);
}

async function run() {
    const root = process.env.NUTRIA_TEST_WORKSPACE;
    assert.ok(root);
    assert.ok(vscode.workspace.isTrusted, 'isolated synthetic test workspace must be trusted');
    const main = vscode.Uri.file(path.join(root, 'main.nutria'));
    const dep = vscode.Uri.file(path.join(root, 'reports', 'report.nutria'));
    const document = await vscode.workspace.openTextDocument(main);
    assert.equal(document.languageId, 'nutria');
    await vscode.window.showTextDocument(document);
    const extension = vscode.extensions.getExtension('nutria-lang.nutria');
    assert.ok(extension, 'extension development host did not load Nutria');
    await extension.activate();

    const replace = async source => {
        const edit = new vscode.WorkspaceEdit();
        edit.replace(main, new vscode.Range(new vscode.Position(0, 0),
            document.positionAt(document.getText().length)), source);
        assert.equal(await vscode.workspace.applyEdit(edit), true);
    };
    await replace(badMain);
    const diagnostics = await waitFor(() => {
        const ds = vscode.languages.getDiagnostics(main);
        return ds.some(d => d.code === 'N2001') ? ds : null;
    }, 'Nutria diagnostics did not appear');
    const bad = diagnostics.find(d => d.code === 'N2001');
    assert.equal(bad.range.start.character, badMain.split('\n')[2].indexOf('missing'));
    await replace(savedMain);
    await waitFor(() => vscode.languages.getDiagnostics(main).length === 0, 'Nutria diagnostic did not clear');

    const location = new vscode.Position(2, savedMain.split('\n')[2].indexOf('Total') + 1);
    const definitions = await vscode.commands.executeCommand('vscode.executeDefinitionProvider', main, location);
    assert.ok(definitions?.length, 'definition provider absent');
    assert.equal(fs.realpathSync((definitions[0].uri || definitions[0].targetUri).fsPath), fs.realpathSync(dep.fsPath));
    const hovers = await vscode.commands.executeCommand('vscode.executeHoverProvider', main, location);
    assert.match(hovers.flatMap(hover => hover.contents.map(content =>
        typeof content === 'string' ? content : content.value)).join('\n'), /Total.*Int/);
    const completions = await vscode.commands.executeCommand(
        'vscode.executeCompletionItemProvider', main,
        new vscode.Position(2, savedMain.split('\n')[2].indexOf('Total')), '.',
    );
    assert.ok(completions?.items.some(item => item.label === 'Total' || item.label.label === 'Total'), 'missing local import completion');
    const format = await vscode.commands.executeCommand('vscode.executeFormatDocumentProvider', main, { tabSize: 4, insertSpaces: true });
    assert.ok(format?.length, 'formatting provider absent');
    // VS Code can split a whole-document edit into smaller edits.
    let formatted = document.getText();
    for (const edit of [...format].sort((a, b) => document.offsetAt(b.range.start) - document.offsetAt(a.range.start))) {
        formatted = formatted.slice(0, document.offsetAt(edit.range.start)) + edit.newText
            + formatted.slice(document.offsetAt(edit.range.end));
    }
    assert.match(formatted, /fun Main\(\) \{/);
    assert.equal(fs.readFileSync(main.fsPath, 'utf8'), savedMain);
    assert.equal(fs.readFileSync(dep.fsPath, 'utf8'), depSaved);

    // Native documentation and parameter hints travel through the same LSP
    // client as user-defined function navigation.
    const native = 'pkg main\nimport io/text as txt\nfun Main() { Println("🙂", txt.Contains("a", "b")) }\n';
    await replace(native);
    const nativeLine = native.split('\n')[2];
    const memberPos = new vscode.Position(2, nativeLine.indexOf('Contains'));
    const nativeCompletions = await vscode.commands.executeCommand(
        'vscode.executeCompletionItemProvider', main, memberPos, '.',
    );
    const contains = nativeCompletions?.items.find(item => item.label === 'Contains' || item.label.label === 'Contains');
    assert.equal(contains?.detail, 'txt.Contains(s: String, part: String) Bool');
    assert.match(typeof contains.documentation === 'string' ? contains.documentation : contains.documentation.value, /txt.Contains\("abc", "b"\)/);
    const nativeHover = await vscode.commands.executeCommand('vscode.executeHoverProvider', main, memberPos.translate(0, 2));
    const hoverText = nativeHover.flatMap(h => h.contents.map(content => typeof content === 'string' ? content : content.value)).join('\n');
    // VS Code converts plaintext LSP hover to escaped Markdown. Assert the
    // displayed text, including the signature and example, not the encoding.
    const displayedHover = hoverText.replace(/&nbsp;/g, ' ').replace(/\\([()])/g, '$1');
    assert.match(displayedHover, /txt.Contains\(s: String, part: String\) Bool/);
    assert.match(displayedHover, /txt.Contains\("abc", "b"\)/);
    const hints = await vscode.commands.executeCommand(
        'vscode.executeSignatureHelpProvider', main, new vscode.Position(2, nativeLine.indexOf('"b"')), ',',
    );
    assert.equal(hints?.activeParameter, 1);
    assert.equal(hints?.signatures[0].label, 'txt.Contains(s: String, part: String) Bool');
    await replace(savedMain);

    // Restart against the same workspace; buffers and diagnostics must
    // be re-synchronized, not left attached to a stale process.
    await vscode.commands.executeCommand('nutria.restartLanguageServer');
    await replace(badMain);
    await waitFor(() => vscode.languages.getDiagnostics(main).some(d => d.code === 'N2001'), 'restart did not restore diagnostics');
    await replace(savedMain);
    await waitFor(() => vscode.languages.getDiagnostics(main).length === 0, 'restart did not clear diagnostics');
    console.log('PASS: VS Code language detection, live diagnostics, UTF-16, definition, hover, completion, format and restart');
}

module.exports = { run };
