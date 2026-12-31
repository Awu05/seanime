import { atom } from "jotai"

export type MediaPreview = { mediaId: number, type: "anime" | "manga" }

const historyAtom = atom<MediaPreview[]>([])

export const currentMediaPreviewAtom = atom(get => get(historyAtom).at(-1))

export const canGoBackInMediaPreviewAtom = atom(get => get(historyAtom).length > 1)

export const openMediaPreviewAtom = atom(null, (get, set, preview: MediaPreview) => {
    const current = get(currentMediaPreviewAtom)
    if (current?.mediaId === preview.mediaId && current.type === preview.type) return
    set(historyAtom, prev => [...prev, preview])
})

export const goBackInMediaPreviewAtom = atom(null, (_, set) => {
    set(historyAtom, prev => prev.length > 1 ? prev.slice(0, -1) : prev)
})

export const closeMediaPreviewAtom = atom(null, (_, set) => {
    set(historyAtom, [])
})
