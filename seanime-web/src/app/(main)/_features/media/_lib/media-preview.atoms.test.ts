import { createStore } from "jotai"
import { beforeEach, describe, expect, it } from "vitest"
import {
    canGoBackInMediaPreviewAtom,
    closeMediaPreviewAtom,
    currentMediaPreviewAtom,
    goBackInMediaPreviewAtom,
    MediaPreview,
    openMediaPreviewAtom,
} from "./media-preview.atoms"

const a: MediaPreview = { mediaId: 1, type: "anime" }
const b: MediaPreview = { mediaId: 2, type: "manga" }
const c: MediaPreview = { mediaId: 3, type: "anime" }

describe("media preview history", () => {
    let store = createStore()
    const current = () => store.get(currentMediaPreviewAtom)
    const canGoBack = () => store.get(canGoBackInMediaPreviewAtom)

    beforeEach(() => {
        store = createStore()
    })

    it("goes back through every title that was opened", () => {
        for (const preview of [a, b, c]) store.set(openMediaPreviewAtom, preview)
        expect(current()).toEqual(c)

        store.set(goBackInMediaPreviewAtom)
        expect(current()).toEqual(b)
        expect(canGoBack()).toBe(true)

        store.set(goBackInMediaPreviewAtom)
        expect(current()).toEqual(a)
        expect(canGoBack()).toBe(false)

        store.set(goBackInMediaPreviewAtom)
        expect(current()).toEqual(a)
    })

    it("does not add the title that is already shown", () => {
        store.set(openMediaPreviewAtom, a)
        store.set(openMediaPreviewAtom, { ...a })
        expect(canGoBack()).toBe(false)
    })

    it("forgets the history once closed", () => {
        store.set(openMediaPreviewAtom, a)
        store.set(openMediaPreviewAtom, b)
        store.set(closeMediaPreviewAtom)
        expect(current()).toBeUndefined()

        store.set(openMediaPreviewAtom, c)
        expect(current()).toEqual(c)
        expect(canGoBack()).toBe(false)
    })
})
