package com.barezen.tnt.ssh

import org.junit.Assert.assertEquals
import org.junit.Test

class SshMetricsParserTest {
    @Test
    fun parsesCollectorOutput() {
        val output = """
            uptime=86461.5
            load=0.52 0.34 0.21
            mem_total=2048000
            mem_avail=512000
            mem_free=100000
            disk=10240000 2560000
            net_rx=123456
            net_tx=654321
            cpu1=1000 500
            cpu2=1100 550
            os=Linux 6.8.0
        """.trimIndent()
        val m = parseSshMetrics(output)
        assertEquals("Linux 6.8.0", m.os)
        assertEquals(86461L, m.uptimeSecs)
        assertEquals(0.52f, m.load1)
        assertEquals(0.34f, m.load5)
        assertEquals(0.21f, m.load15)
        assertEquals(2048000L, m.memTotalKb)
        assertEquals(1536000L, m.memUsedKb)
        assertEquals(10240000L, m.diskTotalKb)
        assertEquals(2560000L, m.diskUsedKb)
        assertEquals(123456L, m.netRxBytes)
        assertEquals(654321L, m.netTxBytes)
        assertEquals(50f, m.cpuPercent, 0.01f)
    }

    @Test
    fun historyKeepsLatestSamples() {
        val base = SshSample(cpu = 1f)
        var history = emptyList<SshSample>()
        for (i in 1..70) history = appendSshHistory(history, base.copy(cpu = i.toFloat()))
        assertEquals(SSH_HISTORY_LIMIT, history.size)
        assertEquals(11f, history.first().cpu)
        assertEquals(70f, history.last().cpu)
    }
}
