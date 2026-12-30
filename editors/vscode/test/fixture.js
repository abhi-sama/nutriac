'use strict';

const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { execFileSync } = require('node:child_process');

const savedMain = 'pkg main\nimport reports\nfun Main(){Println(reports.Total(2), "🙂")}\n';
const depSaved = 'pkg reports\nfun Total(n: Int) Int { return n + 1 }\n';
const badMain = 'pkg main\nimport reports\nfun Main(){Println(reports.Total(2), "🙂", missing)}\n';

function fixture() {
    const dir = fs.realpathSync(fs.mkdtempSync(path.join(os.tmpdir(), 'nutria-vscode-')));
    const project = path.join(dir, 'workspace');
    fs.mkdirSync(path.join(project, 'reports'), { recursive: true });
    fs.writeFileSync(path.join(project, 'main.nutria'), savedMain);
    fs.writeFileSync(path.join(project, 'reports', 'report.nutria'), depSaved);
    let binary = process.env.NUTRIA_TEST_BINARY;
    if (!binary) {
        binary = path.join(dir, process.platform === 'win32' ? 'nutria.exe' : 'nutria');
        execFileSync('go', ['build', '-o', binary, './cmd/nutria'], {
            cwd: path.resolve(__dirname, '../../..'),
            stdio: 'inherit',
            env: { ...process.env, CGO_ENABLED: '0' },
        });
    }
    return {
        dir, binary: path.resolve(binary), project,
        main: path.join(project, 'main.nutria'),
        dep: path.join(project, 'reports', 'report.nutria'),
        cleanup: () => fs.rmSync(dir, { recursive: true, force: true }),
    };
}
module.exports = { fixture, savedMain, depSaved, badMain };
