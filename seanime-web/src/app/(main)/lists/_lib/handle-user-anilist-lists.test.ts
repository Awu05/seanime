import type { AL_AnimeCollection } from "@/api/generated/types"
import { createStore, Provider } from "jotai"
import { createElement } from "react"
import { renderToString } from "react-dom/server"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { __myListsSearch_paramsAtom, MYLISTS_DEFAULT_PARAMS, useHandleUserAnilistLists } from "./handle-user-anilist-lists"

const mocks = vi.hoisted(() => ({ enableAdultContent: true }))

const entries = [
    { media: { id: 1, isAdult: false } },
    { media: { id: 2, isAdult: true } },
]

const collection = {
    MediaListCollection: {
        lists: [
            { name: "Watching", status: "CURRENT", entries },
            { name: "Favorites", isCustomList: true, entries },
        ],
    },
} as AL_AnimeCollection

vi.mock("@/api/hooks/anilist.hooks", () => ({
    useGetRawAnimeCollection: () => ({ data: collection }),
    useGetRawAnimeCollectionTags: () => ({ data: undefined }),
}))
vi.mock("@/api/hooks/manga.hooks", () => ({
    useGetRawAnilistMangaCollection: () => ({ data: undefined }),
    useGetRawAnilistMangaCollectionTags: () => ({ data: undefined }),
}))
vi.mock("@/app/(main)/_hooks/use-server-status", () => ({
    useServerStatus: () => ({ settings: { anilist: { enableAdultContent: mocks.enableAdultContent } } }),
}))

function runHook(isAdult: boolean, options?: { hasAdultToggle: boolean }) {
    const store = createStore()
    store.set(__myListsSearch_paramsAtom, { ...MYLISTS_DEFAULT_PARAMS, isAdult })

    let result!: ReturnType<typeof useHandleUserAnilistLists>

    function Probe() {
        result = useHandleUserAnilistLists("", undefined, options)
        return null
    }

    renderToString(createElement(Provider, { store }, createElement(Probe)))

    return {
        current: result.currentList?.entries?.map(e => e.media?.id).sort(),
        custom: result.customLists[0]?.entries?.map(e => e.media?.id).sort(),
    }
}

describe("user lists adult filter", () => {
    beforeEach(() => {
        mocks.enableAdultContent = true
    })

    it("hides adult entries while the toggle is off", () => {
        expect(runHook(false, { hasAdultToggle: true })).toEqual({ current: [1], custom: [1] })
    })

    it("shows adult entries while the toggle is on", () => {
        expect(runHook(true, { hasAdultToggle: true })).toEqual({ current: [2], custom: [2] })
    })

    it("follows the global setting where there is no toggle", () => {
        expect(runHook(false)).toEqual({ current: [1, 2], custom: [1, 2] })
        mocks.enableAdultContent = false
        expect(runHook(false)).toEqual({ current: [1], custom: [1] })
    })
})
