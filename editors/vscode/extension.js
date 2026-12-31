'use strict';

const path = require('node:path');
const vscode = require('vscode');
const { LanguageClient } = require('vscode-languageclient/node');

let client;
let output;
let pending = Promise.resolve();
let disposed = false;

function documentSelector() {
    return (vscode.workspace.workspaceFolders || [])
        .filter(folder => folder.uri.scheme === 'file')
        .map(folder => ({
            scheme: 'file',
            language: 'nutria',
            pattern: new vscode.RelativePattern(folder, '**/*.{nutria,nu}'),
        }));
}

async function stopClient() {
    const previous = client;
    client = undefined;
    if (previous) {
        await previous.dispose();
    }
}

async function startClient() {
    const selector = documentSelector();
    // A repository must never start an executable merely because it was opened.
    // The existing LSP is read-only, but the selected binary is still code.
    if (disposed || !vscode.workspace.isTrusted || selector.length === 0) {
        output.info('Nutria language server not started: a trusted filesystem workspace is required.');
        return;
    }

    const configured = vscode.workspace.getConfiguration('nutria').get('server.path', '');
    if (configured && !path.isAbsolute(configured)) {
        output.appendLine('nutria.server.path must be an absolute executable path.');
        void vscode.window.showWarningMessage(
            'Nutria: configure an absolute executable path in User Settings, or leave it empty to use PATH.',
        );
        return;
    }

    // Intentionally no shell, downloads, workspace-based executable override,
    // or guest execution. Nutria accepts the same --lsp entry as Zed/Neovim.
    // Omitting transport selects stdio without adding a --stdio CLI flag.
    const serverOptions = {
        command: configured || 'nutria',
        args: ['--lsp'],
    };
    const next = new LanguageClient(
        'nutria',
        'Nutria Language Server',
        serverOptions,
        { documentSelector: selector, outputChannel: output },
    );
    client = next;
    try {
        await next.start();
        output.info("Nutria language server started.");
    } catch (error) {
        output.appendLine('Unable to start Nutria: ' + String(error));
        await stopClient();
        void vscode.window.showWarningMessage(
            'Nutria language server could not start. Install Nutria on PATH or set nutria.server.path in User Settings. Syntax highlighting remains available.',
        );
    }
}

function restart() {
    // Serialize restarts so configuration, trust and folder-change events
    // cannot leave two clients running or stop a newly started client.
    pending = pending.catch(error => output?.appendLine(String(error))).then(async () => {
        await stopClient();
        await startClient();
    }).catch(error => output?.appendLine('Nutria language server: ' + String(error)));
    return pending;
}

function activate(context) {
    disposed = false;
    output = vscode.window.createOutputChannel('Nutria', { log: true });
    context.subscriptions.push(output);
    context.subscriptions.push(vscode.commands.registerCommand('nutria.restartLanguageServer', restart));
    context.subscriptions.push(vscode.workspace.onDidGrantWorkspaceTrust(restart));
    context.subscriptions.push(vscode.workspace.onDidChangeWorkspaceFolders(restart));
    context.subscriptions.push(vscode.workspace.onDidChangeConfiguration(event => {
        if (event.affectsConfiguration('nutria.server.path')) {
            void restart();
        }
    }));
    return restart();
}

async function deactivate() {
    disposed = true;
    await pending;
    await stopClient();
}

module.exports = { activate, deactivate };
