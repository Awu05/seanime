import { describe, expect, it } from "vitest"
import { DEFAULT_COLLECTION_PARAMS, setAdultFilter } from "./filtering"

describe("setAdultFilter", () => {
    const filtered = { ...DEFAULT_COLLECTION_PARAMS, genre: ["Hentai"], tags: ["Nudity"], year: "2020" }

    it("clears the genres and tags when turned off, and keeps the other filters", () => {
        const params = { ...filtered, isAdult: true }
        setAdultFilter(params, false)
        expect(params).toEqual({ ...filtered, isAdult: false, genre: null, tags: null })
    })

    it("keeps every filter when turned on", () => {
        const params = { ...filtered, isAdult: false }
        setAdultFilter(params, true)
        expect(params).toEqual({ ...filtered, isAdult: true })
    })
})
