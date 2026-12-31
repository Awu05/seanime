import type { Anime_LibraryCollection } from "@/api/generated/types"
import { createStore, Provider } from "jotai"
import { createElement } from "react"
import { renderToString } from "react-dom/server"
import { beforeEach, describe, expect, it, vi } from "vitest"
import { __library_paramsAtom, DETAILED_LIBRARY_DEFAULT_PARAMS, useHandleDetailedLibraryCollection } from "./handle-detailed-library-collection"

const mocks = vi.hoisted(() => ({ enableAdultContent: true }))

const library = {
    lists: [{
        type: "CURRENT",
        status: "CURRENT",
        entries: [
            { mediaId: 1, media: { id: 1, isAdult: false, genres: ["Action"] } },
            { mediaId: 2, media: { id: 2, isAdult: true, genres: ["Hentai"] } },
            { mediaId: 3, media: { id: 3, genres: ["Comedy"] } },
        ],
    }],
} as Anime_LibraryCollection

vi.mock("@/api/hooks/anilist.hooks", () => ({ useGetRawAnimeCollectionTags: () => ({ data: undefined }) }))
vi.mock("@/api/hooks/anime_collection.hooks", () => ({ useGetLibraryCollection: () => ({ data: library, isLoading: false }) }))
vi.mock("@/api/hooks/continuity.hooks", () => ({ useGetContinuityWatchHistory: () => ({ data: undefined }) }))
vi.mock("@/lib/theme/theme-hooks", () => ({ useThemeSettings: () => ({ animeLibraryCollectionDefaultSorting: "TITLE" }) }))
vi.mock("@/app/(main)/_hooks/use-server-status", () => ({
    useServerStatus: () => ({ settings: { anilist: { enableAdultContent: mocks.enableAdultContent } } }),
}))

function runHook(isAdult: boolean) {
    const store = createStore()
    store.set(__library_paramsAtom, { ...DETAILED_LIBRARY_DEFAULT_PARAMS, isAdult })

    let result!: ReturnType<typeof useHandleDetailedLibraryCollection>

    function Probe() {
        result = useHandleDetailedLibraryCollection()
        return null
    }

    renderToString(createElement(Provider, { store }, createElement(Probe)))

    return {
        lists: result.libraryCollectionList.flatMap(l => l.entries ?? []).map(e => e.mediaId).sort(),
        merged: result.libraryEntries.map(e => e.mediaId).sort(),
        genres: result.libraryGenres,
    }
}

describe("detailed library adult filter", () => {
    beforeEach(() => {
        mocks.enableAdultContent = true
    })

    it("hides adult entries and their genres while the toggle is off", () => {
        expect(runHook(false)).toEqual({ lists: [1, 3], merged: [1, 3], genres: ["Action", "Comedy"] })
    })

    it("shows adult entries while the toggle is on", () => {
        expect(runHook(true)).toEqual({ lists: [2], merged: [2], genres: ["Hentai"] })
    })

    it("never shows adult entries when the global setting is off", () => {
        mocks.enableAdultContent = false
        expect(runHook(false).lists).toEqual([1, 3])
        expect(runHook(true).lists).toEqual([])
    })
})
