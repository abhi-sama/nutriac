-- Neovim's native LSP client (0.9+). No plugin-manager or lspconfig dependency.
local M = {}

local function start(bufnr, opts)
    local path = vim.api.nvim_buf_get_name(bufnr)
    if path == "" or vim.bo[bufnr].buftype ~= "" then
        return
    end
    -- The server discovers an entry package via the nearest ancestor main.nutria.
    -- Do not attach to unrelated files or guess an entry point.
    local entries = vim.fs.find("main.nutria", {
        path = vim.fs.dirname(path),
        upward = true,
        type = "file",
    })
    if not entries[1] then
        return
    end
    vim.lsp.start({
        name = "nutria",
        cmd = { opts.binary or "nutria", "--lsp" },
        root_dir = vim.fs.dirname(entries[1]),
        on_attach = function(client, buffer)
            if vim.bo[buffer].omnifunc == "" then
                vim.bo[buffer].omnifunc = "v:lua.vim.lsp.omnifunc"
            end
            if opts.on_attach then
                opts.on_attach(client, buffer)
            end
        end,
        capabilities = opts.capabilities,
    }, { bufnr = bufnr })
end

function M.setup(opts)
    opts = opts or {}
    local group = vim.api.nvim_create_augroup("NutriaLsp", { clear = true })
    vim.api.nvim_create_autocmd("FileType", {
        group = group,
        pattern = "nutria",
        callback = function(event)
            start(event.buf, opts)
        end,
    })
    -- Also support setup after a Nutria buffer has been opened.
    for _, bufnr in ipairs(vim.api.nvim_list_bufs()) do
        if vim.api.nvim_buf_is_loaded(bufnr) and vim.bo[bufnr].filetype == "nutria" then
            start(bufnr, opts)
        end
    end
end

return M
