package com.hworks.hbetterbot.ui

import org.junit.Assert.assertEquals
import org.junit.Test

class H_PlainNotesTest {
    @Test
    fun `marks go, words stay, the files are left out`() {
        val md = "# First\r\n\r\n- **Bold** and `code`\r\n* See the [changelog](https://example.com/a_b).\r\n\r\n## Downloads\r\n\r\n| File | What |\r\n|---|---|\r\n"
        assertEquals(listOf("First", "• Bold and code", "• See the changelog."), plainNotes(md))
    }

    @Test
    fun `notes without a list of files are shown whole`() {
        assertEquals(listOf("• One", "Two [not a link]"), plainNotes("- One\n\nTwo [not a link]\n"))
        assertEquals(emptyList<String>(), plainNotes(""))
    }
}
