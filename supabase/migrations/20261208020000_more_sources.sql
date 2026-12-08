-- DART 전자공시를 뉴스 소스로 추가
alter table public.news drop constraint if exists news_source_type_check;
alter table public.news add constraint news_source_type_check
  check (source_type in ('rss','google_news','gdelt','naver','cryptopanic','dart'));
