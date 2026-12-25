.pragma library

function formatTime(ts) {
    if (!ts || ts <= 0) return ""
    var d = new Date(ts * 1000)
    var now = new Date()
    var hh = ("0" + d.getHours()).slice(-2)
    var mm = ("0" + d.getMinutes()).slice(-2)
    if (d.getDate() === now.getDate() && d.getMonth() === now.getMonth() && d.getFullYear() === now.getFullYear()) {
        return hh + ":" + mm
    }
    var dd = ("0" + d.getDate()).slice(-2)
    var mo = ("0" + (d.getMonth() + 1)).slice(-2)
    return dd + "." + mo + " " + hh + ":" + mm
}

function formatDuration(sec) {
    sec = Math.max(0, Math.floor(sec || 0))
    var m = Math.floor(sec / 60)
    var s = sec % 60
    return ("0" + m).slice(-2) + ":" + ("0" + s).slice(-2)
}

function formatSize(bytes) {
    if (!bytes || bytes <= 0) return ""
    if (bytes < 1024) return bytes + " B"
    if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + " KB"
    return (bytes / (1024 * 1024)).toFixed(1) + " MB"
}

function initials(name) {
    if (!name) return "?"
    var parts = String(name).trim().split(/\s+/)
    if (parts.length >= 2) {
        return (parts[0].charAt(0) + parts[1].charAt(0)).toUpperCase()
    }
    return String(name).trim().slice(0, 2).toUpperCase()
}

function avatarColor(seed) {
    var palette = ["#075E54", "#128C7E", "#25D366", "#1E88E5", "#8E24AA", "#D81B60", "#FB8C00", "#00897B", "#3949AB"]
    var h = 0
    var s = String(seed || "")
    for (var i = 0; i < s.length; i++) {
        h = (h * 31 + s.charCodeAt(i)) & 0x7fffffff
    }
    return palette[h % palette.length]
}

function callPhaseLabel(phase, direction) {
    switch (phase) {
    case "calling": return "Dzwonienie…"
    case "ringing": return direction === "incoming" ? "Połączenie przychodzące…" : "Dzwoni…"
    case "connecting": return "Łączenie szyfrowane (MLow)…"
    case "active": return "Połączenie aktywne"
    case "waiting_room": return "Poczekalnia połączenia…"
    case "ended": return "Połączenie zakończone"
    default: return "Bezczynny"
    }
}

function formatPhone(raw) {
    if (!raw) return ""
    var s = String(raw).trim()
    if (s.indexOf("@lid") >= 0 || s.indexOf("@g.us") >= 0) return ""
    var digits = s.replace(/[^0-9]/g, "")
    if (digits.length < 7 || digits.length > 15) return ""
    if (digits.indexOf("48") === 0 && digits.length === 11) {
        return "+48 " + digits.slice(2, 5) + " " + digits.slice(5, 8) + " " + digits.slice(8, 11)
    }
    if (digits.indexOf("1") === 0 && digits.length === 11) {
        return "+1 " + digits.slice(1, 4) + " " + digits.slice(4, 7) + " " + digits.slice(7, 11)
    }
    if (digits.indexOf("44") === 0 && digits.length === 12) {
        return "+44 " + digits.slice(2, 6) + " " + digits.slice(6, 12)
    }
    if (digits.length === 11) {
        return "+" + digits.slice(0, 2) + " " + digits.slice(2, 5) + " " + digits.slice(5, 8) + " " + digits.slice(8, 11)
    }
    if (digits.length === 12) {
        return "+" + digits.slice(0, 2) + " " + digits.slice(2, 5) + " " + digits.slice(5, 8) + " " + digits.slice(8, 12)
    }
    return "+" + digits
}
