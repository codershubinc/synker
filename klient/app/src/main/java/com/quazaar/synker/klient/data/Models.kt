package com.quazaar.synker.klient.data

import kotlinx.serialization.SerialName
import kotlinx.serialization.Serializable

@Serializable
data class NotificationPush(
    val id: String,
    @SerialName("app_name") val appName: String,
    val title: String,
    val body: String,
    @SerialName("icon_url") val iconUrl: String? = null,
    @SerialName("is_silent") val isSilent: Boolean = false
)

data class TrackStat(
    val songId: String,
    val title: String,
    val artists: List<String>,
    val album: String = "",
    val playCount: Int,
    val firstPlayed: Long,
    val lastPlayed: Long,
    val artworkPath: String? = null,
    val totalSeconds: Long = 0L
)

data class PlayLog(
    val id: Long,
    val songId: String,
    val title: String,
    val artists: List<String>,
    val album: String = "",
    val timestamp: Long,
    val artworkPath: String? = null
)

data class CurrentlyPlaying(
    val songId: String,
    val title: String,
    val artists: List<String>,
    val album: String = "",
    val isPlaying: Boolean = true,
    val artworkPath: String? = null,
    val firstDetectedAt: Long = System.currentTimeMillis(),
    val isCommitted: Boolean = false,
    val currentSongSeconds: Long = 0L
)

data class DayStat(
    val date: String,          // e.g. "2026-09-27"
    val dayLabel: String,      // e.g. "Today", "Yesterday", "Sat, Sep 26"
    val totalSeconds: Long,    // total seconds listened on that day
    val playCount: Int         // plays recorded on that day
)

data class RestoreResult(
    val success: Boolean,
    val tracksCount: Int = 0,
    val playsCount: Int = 0,
    val totalSeconds: Long = 0L,
    val errorMessage: String? = null
)
