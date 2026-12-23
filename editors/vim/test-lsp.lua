-- Test the actual native Neovim client and Nutria server in a clean instance.
local function check(condition, message)
    if not condition then
        error(message)
    end
end

local function run()
    vim.opt.runtimepath:prepend(vim.env.NUTRIA_VIM)
    vim.cmd("filetype plugin on")
    vim.cmd("syntax on")
    require("nutria").setup({ binary = vim.env.NUTRIA_BINARY })
    vim.cmd("edit " .. vim.fn.fnameescape(vim.env.NUTRIA_FIXTURE))
    local bufnr = vim.api.nvim_get_current_buf()
    check(vim.bo.filetype == "nutria", "filetype not detected")
    check(vim.wait(5000, function()
        for _, client in pairs(vim.lsp.get_active_clients()) do
            if client.name == "nutria" and client.initialized and vim.lsp.buf_is_attached(bufnr, client.id) then
                return true
            end
        end
        return false
    end), "Nutria server did not initialize")

    check(vim.bo[bufnr].omnifunc == "v:lua.vim.lsp.omnifunc", "LSP completion is not enabled")

    local lines = vim.api.nvim_buf_get_lines(bufnr, 0, -1, false)
    local row, column
    for i, line in ipairs(lines) do
        local found = line:find("Transition(job, Event.Start)", 1, true)
        if found then
            row, column = i - 1, found - 1
            break
        end
    end
    check(row ~= nil, "fixture missing call")
    local params = {
        textDocument = { uri = vim.uri_from_bufnr(bufnr) },
        position = { line = row, character = column },
    }
    local replies = vim.lsp.buf_request_sync(bufnr, "textDocument/hover", params, 5000) or {}
    local found = false
    for _, reply in pairs(replies) do
        if reply.result and reply.result.contents.value:find("fun Transition", 1, true) then
            found = true
        end
    end
    check(found, "real LSP did not return function signature")

    local function request(method, text, offset)
        for i, line in ipairs(lines) do
            local start = line:find(text, 1, true)
            if start then
                local responses = vim.lsp.buf_request_sync(bufnr, method, {
                    textDocument = { uri = vim.uri_from_bufnr(bufnr) },
                    position = { line = i - 1, character = start - 1 + offset },
                }, 5000) or {}
                for _, response in pairs(responses) do
                    return response.result
                end
            end
        end
        error("fixture missing query: " .. text)
    end

    local function has_label(result, label)
        for _, item in ipairs((result or {}).items or {}) do
            if item.label == label then
                return true
            end
        end
        return false
    end

    local members = request("textDocument/completion", "job.Attempt()", #"job.")
    check(has_label(members, "Attempt"), "missing record method completion")
    check(has_label(members, "phase"), "missing record field completion")
    local variants = request("textDocument/completion", "Event.Start).phase", #"Event.")
    check(has_label(variants, "Start") and has_label(variants, "Stop"), "missing enum variant completion")
    local method = request("textDocument/definition", "job.Attempt()", #"job.")
    check(method and lines[method.range.start.line + 1]:find("Job::Attempt", 1, true), "missing record method definition")
    local field = request("textDocument/definition", "self.attempt", #"self.")
    check(field and lines[field.range.start.line + 1]:find("record Job", 1, true), "missing record field definition")
    local hover = request("textDocument/hover", "job.Attempt()", #"job.")
    check(hover and hover.contents.value:find("Attempt", 1, true), "missing record method hover")

    local broken = lines[row + 1]:gsub("%.phase", ".missing")
    check(broken ~= lines[row + 1], "fixture missing field")
    vim.api.nvim_buf_set_lines(bufnr, row, row + 1, false, { broken })
    check(vim.wait(5000, function()
        for _, diagnostic in ipairs(vim.diagnostic.get(bufnr)) do
            if diagnostic.code == "N3026" then
                return true
            end
        end
        return false
    end), "missing expected record diagnostic for unsaved change")

    vim.api.nvim_buf_set_lines(bufnr, row, row + 1, false, { lines[row + 1] })
    check(vim.wait(5000, function()
        return #vim.diagnostic.get(bufnr) == 0
    end), "diagnostics did not clear")
end

local ok, message = pcall(run)
if not ok then
    io.stderr:write(tostring(message) .. "\n")
    vim.cmd("cquit")
else
    vim.cmd("qa!")
end
