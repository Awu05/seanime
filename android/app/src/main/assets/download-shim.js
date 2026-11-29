// Injected at document start into the Seanime server's pages only.
//
// The web UI saves files (log and profile exports, issue reports) by clicking
// an <a download> whose href is a blob: URL. Android's WebView can't hand a
// blob: URL to another app, so this catches those clicks and sends the file's
// contents to the app (window.SeanimeDownloadBridge, a WebMessageListener),
// which asks where to save it.
(function () {
    if (window.__seanimeDownloads) return
    var bridge = window.SeanimeDownloadBridge
    if (!bridge) return

    // Remember blobs by URL: pages usually revoke the URL right after click().
    var blobs = new Map()
    var createObjectURL = URL.createObjectURL
    var revokeObjectURL = URL.revokeObjectURL
    URL.createObjectURL = function (obj) {
        var url = createObjectURL.apply(this, arguments)
        if (obj instanceof Blob) blobs.set(url, obj)
        return url
    }
    URL.revokeObjectURL = function (url) {
        setTimeout(function () {
            blobs.delete(url)
        }, 60000)
        return revokeObjectURL.apply(this, arguments)
    }

    function save(href, name) {
        var known = blobs.get(href)
        var blob = known
            ? Promise.resolve(known)
            : fetch(href).then(function (r) {
                return r.blob()
            })
        blob.then(function (b) {
            var reader = new FileReader()
            reader.onload = function () {
                bridge.postMessage(JSON.stringify({
                    name: name || "download",
                    mime: b.type || "application/octet-stream",
                    data: reader.result, // data:<mime>;base64,<...>
                }))
            }
            reader.onerror = function () {
                bridge.postMessage(JSON.stringify({ error: String(reader.error) }))
            }
            reader.readAsDataURL(b)
        }).catch(function (e) {
            bridge.postMessage(JSON.stringify({ error: String(e) }))
        })
    }

    function isLocalDownload(a) {
        var href = a.href || ""
        return a.hasAttribute("download") && (href.indexOf("blob:") === 0 || href.indexOf("data:") === 0)
    }

    // link.click() from code (how the web UI downloads)
    var click = HTMLAnchorElement.prototype.click
    HTMLAnchorElement.prototype.click = function () {
        if (isLocalDownload(this)) {
            save(this.href, this.getAttribute("download"))
            return
        }
        return click.apply(this, arguments)
    }

    // A user tapping such a link
    document.addEventListener("click", function (e) {
        var a = e.target && e.target.closest ? e.target.closest("a") : null
        if (a && isLocalDownload(a)) {
            e.preventDefault()
            save(a.href, a.getAttribute("download"))
        }
    }, true)

    // Used by the app for blob: downloads that reached its DownloadListener anyway.
    window.__seanimeDownloads = { save: save }
})()
