package pkgmgr

// 每个 JDK 主版本只保留一份可拉取的已核对镜像，旧版本使用发行方的归档镜像。
// JDK 21 保留为安装窗口的默认版本。
var javaReleases = []Release{
	{Version: "21.0.13.1+2", URL: "eclipse-temurin:21.0.13.1_2-jdk-noble"},
	{Version: "27.0.1.1", URL: "azul-zulu:27.30-27.0.1.1-jdk-debian13"},
	{Version: "26.0.2.1", URL: "azul-zulu:26.32-26.0.2.1-jdk-debian13"},
	{Version: "25.0.5.1+2", URL: "eclipse-temurin:25.0.5.1_2-jdk-noble"},
	{Version: "24.0.2", URL: "azul/zulu-openjdk:24.0.2-24.32"},
	{Version: "23.0.2", URL: "azul/zulu-openjdk:23.0.2-23.32"},
	{Version: "22.0.2", URL: "azul/zulu-openjdk:22.0.2-22.32"},
	{Version: "20.0.2", URL: "azul/zulu-openjdk:20.0.2-20.32.11"},
	{Version: "19.0.2", URL: "azul/zulu-openjdk:19.0.2"},
	{Version: "18.0.2.1", URL: "openjdk:18.0.2.1-jdk-buster"},
	{Version: "17.0.21.1+2", URL: "eclipse-temurin:17.0.21.1_2-jdk-noble"},
	{Version: "16.0.2", URL: "openjdk:16.0.2-jdk"},
	{Version: "15.0.10", URL: "azul/zulu-openjdk:15.0.10-15.46.17"},
	{Version: "14.0.2", URL: "bellsoft/liberica-openjdk-debian:14.0.2-13"},
	{Version: "13.0.14", URL: "azul/zulu-openjdk:13.0.14-13.54.17", Platform: "linux/amd64"},
	{Version: "12.0.2", URL: "bellsoft/liberica-openjdk-debian:12.0.2"},
	{Version: "11.0.33.1+1", URL: "eclipse-temurin:11.0.33.1_1-jdk-noble"},
	{Version: "10.0.2", URL: "openjdk:10.0.2-13-jdk"},
	{Version: "9.0.4", URL: "openjdk:9.0.4-12-jdk"},
	{Version: "8u514-b01", URL: "eclipse-temurin:8u514-b01-jdk-noble"},
	{Version: "7u352", URL: "azul/zulu-openjdk:7u352-7.56.0.11", Platform: "linux/amd64"},
}
