'use strict';

const fs = require('node:fs');
const path = require('node:path');
const { runTests } = require('@vscode/test-electron');
const { fixture } = require('./fixture');

async function main() {
    const f = fixture();
    const userDir = path.join(f.dir, 'profile');
    const extensionDir = path.join(f.dir, 'extensions');
    fs.mkdirSync(path.join(userDir, 'User'), { recursive: true });
    fs.mkdirSync(extensionDir);
    fs.writeFileSync(path.join(userDir, 'User', 'settings.json'), JSON.stringify({
        'nutria.server.path': f.binary,
        'telemetry.telemetryLevel': 'off',
        'update.mode': 'none',
        'extensions.autoUpdate': false,
        'workbench.startupEditor': 'none',
        'chat.disableAIFeatures': true,
    }));
    try {
        await runTests({
            // Set VSCODE_EXECUTABLE_PATH to reuse a suitable installed editor.
            // CI/downloads use a pinned editor rather than changing a developer's install.
            ...(process.env.VSCODE_EXECUTABLE_PATH
                ? { vscodeExecutablePath: process.env.VSCODE_EXECUTABLE_PATH }
                : { version: '1.151.1' }),
            extensionDevelopmentPath: path.resolve(__dirname, '..'),
            extensionTestsPath: path.join(__dirname, 'vscode-host.test.js'),
            extensionTestsEnv: { NUTRIA_TEST_WORKSPACE: f.project },
            launchArgs: [
                f.project,
                '--user-data-dir', userDir,
                '--extensions-dir', extensionDir,
                '--disable-extensions',
                '--skip-welcome',
                '--skip-release-notes',
                '--disable-gpu',
            ],
        });
    } catch (error) {
        // Preserve only the synthetic profile's Nutria log on failure.
        const logs = path.join(userDir, 'logs');
        function visit(dir) {
            if (!fs.existsSync(dir)) return;
            for (const entry of fs.readdirSync(dir, {withFileTypes: true})) {
                const full = path.join(dir, entry.name);
                if (entry.isDirectory()) visit(full);
                else if (/nutria.*\.log$/i.test(entry.name)) {
                    console.error(fs.readFileSync(full, 'utf8'));
                }
            }
        }
        visit(logs);
        throw error;
    } finally {
        f.cleanup();
    }
}
main().catch(error => {
    console.error(error);
    process.exitCode = 1;
});
