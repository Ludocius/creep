package com.example.preview

import org.springframework.http.HttpMethod
import org.springframework.http.ResponseEntity
import org.springframework.web.bind.annotation.PostMapping
import org.springframework.web.bind.annotation.RequestBody
import org.springframework.web.bind.annotation.RequestHeader
import org.springframework.web.bind.annotation.RestController
import org.springframework.web.client.RestTemplate

data class PreviewRequest(val url: String)

@RestController
class PreviewController(
    private val restTemplate: RestTemplate,
    private val audit: AuditLog,
) {
    @PostMapping("/preview")
    fun preview(
        @RequestBody request: PreviewRequest,
        @RequestHeader("X-Tenant") tenant: String,
    ): ResponseEntity<String> {
        audit.record(tenant, "preview")
        val target = request.url.trim()
        val response = restTemplate.exchange(
            target,
            HttpMethod.GET,
            null,
            String::class.java,
        )
        return ResponseEntity.ok(response.body)
    }
}
