package com.example.starter

import com.example.starter.data.isBelow
import org.junit.Assert.assertEquals
import org.junit.Test

class AppVersionTest {
    @Test
    fun comparesNumberByNumber() {
        val cases = mapOf(
            ("1.3.9" to "1.4.0") to true,
            ("1.4.0" to "1.4.0") to false,
            ("1.9.0" to "1.10.0") to true,
            ("2" to "1.10.0") to false,
            ("1.4" to "1.4.0") to false,
            ("1.4.0-homolog" to "1.4.0") to false,
        )
        for ((versions, expected) in cases) {
            assertEquals("$versions", expected, isBelow(versions.first, versions.second))
        }
    }
}
