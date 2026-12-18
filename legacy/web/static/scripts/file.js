/**
 * 判断是不是 markdown 文件
 * # `` ** __ _ * > -
 * @param content
 * @return {boolean}
 */
function isMarkdown(content) {
  return content.split('\n').some(function (line) {
    // heading
    if (/^#+/.test(line)) {
      // console.log('is-markdown: heading')
      return true
    }
    // // inline code
    // if (/`.+?`/.test(line)) {
    //   return true
    // }
    // block code
    if (/^```/.test(line)) {
      // console.log('is-markdown: block code')
      return true
    }
    // quoteblock
    if (/^\s*>/.test(line)) {
      // console.log('is-markdown: quoteblock')
      return true
    }
    // link/image
    if (/\[.+?]\(.+?\)/.test(line)) {
      // console.log('is-markdown: link/image')
      return true
    }
    // table
    if (/^\|\s*:?-+:?\s*\|/.test(line)) {
      // console.log('is-markdown: table')
      return true
    }
    return false
  })
}

function loadImage(url) {
  var imgContainer = $('<div class="img-only">')
  imgContainer.on('dblclick', function () {
    $(document.body).toggleClass('image-full')
  })

  var img = new Image()
  img.src = url
  imgContainer.append(img)

  $('#content').empty().append(imgContainer)
}

function initMarked() {
  hljs
  var instance = new marked.Marked(
    markedHighlight.markedHighlight({
      langPrefix: 'hljs lang-',
      highlight: function (code, language) {
        if (language === 'mermaid') {
          var id = Math.random().toString().split('.')[1]
          return (
            '<div class="mermaid"><div class="mermaid-target" id="mermaid-' +
            id +
            '"></div><template>' +
            code +
            '</template></div>'
          )
        }
        const validLanguage = hljs.getLanguage(language)
          ? language
          : 'plaintext'

        return hljs.highlight(validLanguage, code).value
      }
    })
  )

  // 指定渲染器
  instance.use({
    renderer: {
      image: function (href, title, alt) {
        if (href.indexOf('https://') === 0 || href.indexOf('http://') === 0) {
          // 对于指定了主机头的地址，不作处理
        } else {
          const pathList = window.location.pathname.split('/')
          // 移除前置的 /projects
          // 前置变更为 /raw
          pathList[1] = 'raw'
          // 移除后面的文件名
          // 将图片添加到后面
          pathList[pathList.length - 1] = encodeURI(href)
          href = pathList.join('/')
        }

        title = title || ''
        alt = alt || ''
        const image =
          '<img src="' + href + '" title="' + title + '" alt="' + alt + '" />'
        return image
      }
    }
  })
  return instance
}

function useKkFileView(url, contentElement) {
  var loading = $('<span>正在处理文档 ...</span>')
  window.addEventListener('message', function (e) {
    if (e.data && e.data.type === 'ready') {
      loading.remove()
    }
  })
  var iframe = document.createElement('iframe')
  iframe.name = 'preview'
  iframe.id = 'iframe-preview'
  contentElement.empty().append(loading).append(iframe)
  url = `${window.location.origin}${url}`
  window.open(window.kkfileview + '/onlinePreview?url=' + encodeURIComponent(Base64.encode(decodeURI(url))), 'preview')
}

function loadHtml(content) {
  if (!content) {
    return
  }
  // 移除markdown代码块标记
  var temp = content.split('\n')
  if (temp.length > 0) {
    if (temp[0][0] === '`') {
      temp.shift()
    }
  }
  if (temp.length > 0) {
    if (temp[temp.length - 1][0] === '`') {
      temp.pop()
    }
  }
  content = temp.join('\n')
  content.replace('<head>', '<base path="/raw/" /><head>')
  var iframe = document.createElement('iframe')
  iframe.name = 'preview'
  iframe.id = 'iframe-preview'
  iframe.srcdoc = content
  $('#content').empty().append(iframe)
}

const markdownRender = initMarked()

function loadFile(url, file) {
  var contentElement = $('#content').html('加载中...')

  var ext = file.split('.').pop().toLowerCase()
  if (['png', 'bmp', 'jpg', 'jpeg', 'gif'].indexOf(ext) > -1) {
    loadImage(url)
    return
  }

  if (['xmind', 'vsdx', 'xls', 'xlsx', 'doc', 'docx'].indexOf(ext) !== -1) {
    useKkFileView(url, contentElement)
    return
  }

  $.get(url)
    .then(function (content, state, xhr) {
      var contentType = xhr.getResponseHeader('content-type')
      if (Object.prototype.toString.call(content) === '[object XMLDocument]') {
        contentElement.empty().append(content.documentElement)
        return
      }
  
      if (ext === 'html') {
        loadHtml(content)
        return
      }

      if (/text\/html/.test(contentType)) {
        // 修正: 响应的 html 中空白字符不展示的问题
        if (ext === 'docx') {
          content = '<style>#content{white-space: pre;}</style>' + content
        }
        contentElement.html(content)
        return
      }

      if (/image\//.test(contentType)) {
        loadImage(url)
        return
      }

      if (!isMarkdown(content)) {
        contentElement.empty().append($('<pre>').text(content))
        return
      }
      var html = markdownRender.parse(content)
      contentElement.html(html).addClass('is-markdown')
      if (window.mermaid) {
        $('div.mermaid').each(function () {
          var el = $(this)
          var tpl = el.find('template')
          var id = el.find('.mermaid-target').attr('id')
          try {
            mermaid.render(
              id,
              tpl.html().replace(/&gt;/g, '>').replace(/&lt;/g, '<')
            ).then(function (data) {
              el.html(data.svg)
            })
          } catch (e) {
            console.log(e)
          }
        })
      }
    })
    .then(function () {
      contentElement.find('table').addClass('table table-bordered table-sm')
      // 目录
      var headings = contentElement.find('h1, h2, h3, h4, h5, h6, h7')
      if (!headings.length) {
        return
      }
      var catalog = $('#file-catalog')
      if (!catalog.length) {
        catalog = $('<div id="file-catalog">')
        var catalogBar = $(
          '<div id="file-catalog--bar"><span class="catalog-title">::目录</span></div>'
        )
        catalog.append(catalogBar)
        var btn = $('<a href="javascript:" class="btn"></a>')
        btn.on('click', function () {
          catalog.toggleClass('collapsed')
        })
        catalogBar.append(btn)
      }
      catalog.removeClass('collapsed')
      $('div.item-content.active').parent().append(catalog)
      headings.each(function (i, heading) {
        // var anchorId = 'anchor-heading-' + i
        var anchorId = encodeURI($.trim($(heading).text()))
        var anchor = $(heading).find('a')
        if (!anchor.length) {
          anchor = $(`<a href="#${anchorId}" id="${anchorId}">#</a>`)
          $(heading).prepend(anchor)
        }
        var indent = parseInt(heading.tagName[1]) - 1
        var headingText = $(heading).text().toLowerCase()
        catalog.append(
          `<div class="heading-item heading-lv-${indent}" style="text-indent: ${indent}em"><a href="#${anchorId}" title="${headingText}">${headingText}</a></div>`
        )
      })
    })
    .then(function () {
      var hash = window.location.hash.substring(1)
      if (!hash) {
        return
      }
      var heading = document.getElementById(hash)
      if (!heading) {
        return
      }
      heading.scrollIntoView()
    })
    .catch(function (e) {
      console.warn(e)
      contentElement.html(
        `<div class="err text-muted m-5">File ${e.statusText}: <b>${decodeURI(
          file
        )}</b></div>`
      )
    })
}

var users = {}
var userQueue = {}

/**
 * 加载用户名和头像
 */
function getUserInfo(origin, user, callback) {
  if (users[user]) {
    callback(users[user])
    return
  }
  if (userQueue[user]) {
    userQueue[user].push(callback)
    return
  }
  userQueue[user] = [callback]
  $.get('/proxy/', {
    target: origin + '/api/v1/users/' + user
  })
    .then(function (response) {
      users[user] = {
        avatar: response.avatar_url,
        name: response.full_name || user
      }
      var callbacks = userQueue[user]
      delete userQueue[user]
      callbacks.forEach(function (callback) {
        callback(users[user])
      })
    })
    .catch(function () {
    })
}

function highlightCurrentFile(editUrl) {
  // 高亮当前文件
  var current = decodeURI(window.location.pathname)
  var catalog = $('#catalog')
  // var origin = new URL(editUrl).origin
  catalog.find('span[data-user]').each(function () {
    var el = $(this)
    var user = el.attr('data-user')
    el.text(user[0]).attr('title', '用户 ' + user + ' 最后更新')
    // getUserInfo(origin, user, function (info) {
    //   var title = "用户 " + info.name + " 最后更新";
    //   if (info.avatar) {
    //     el.before(
    //       $(
    //         '<img width="16" height="16"' +
    //           ' style="vertical-align: -3px;margin-right: 2px" title="' +
    //           title +
    //           '">'
    //       ).attr("src", info.avatar)
    //     );
    //     el.hide();
    //     return;
    //   }
    //   el.text(info.name[0]).attr("title", title);
    // });
  })
  catalog.find('a[href]').each(function () {
    var item = this
    var link = decodeURI($(item).attr('href'))
    if (link !== current) {
      return
    }

    $(item).parentsUntil('#catalog').each(function name() {
      const node = $(this)
      if (node.hasClass('collapsed')) {
        node.removeClass('collapsed')
      }
    })
    $(item).removeAttr('href').parent().addClass('active')
    var msg = $(item).next()
    var user = msg.find('span[data-user]')
    $('#update-user').text(user.attr('data-user'))
    var date = user.next()
    $('#update-date')
      .text(date.text())
      .attr('datetime', date.attr('datetime'))
      .attr('title', date.attr('datetime'))
    setTimeout(function () {
      // getUserInfo(origin, user.attr("data-user"), function (info) {
      //   if (info.avatar) {
      //     $("#update-user").before(
      //       $(
      //         '<img width="16" height="16" style="vertical-align: -3px;margin-right: 2px">'
      //       ).attr("src", info.avatar)
      //     );
      //   }
      //   $("#update-user").text(info.name);
      // });
      item.scrollIntoView()
    }, 500)
    return false
  })
}

function highlightLastUpdatedFile() {
  const items = $('#catalog').find('.item-content.is-file [datetime]')

  items.sort(function (a, b) {
    const timestampA = new Date($(a).attr('datetime'))
    const timestampB = new Date($(b).attr('datetime'))
    return timestampB - timestampA
  })

  const now = new Date()
  const day = 12 * 60 * 60 * 1000
  items.each(function () {
    const date = new Date($(this).attr('datetime'))
    if (now - date > day) {
      return
    }
    $(this).css('color', 'red')
  })
}

$(function () {
  if (window.mermaid) {
    var config = {
      startOnLoad: false,
      flowchart: {useMaxWidth: true, htmlLabels: true}
    }
    mermaid.initialize(config)
  }

  // 调整大小支持
  var handle = $('#resize-handle')
  var sidebar = $('#sidebar')
  var content = $('#content')

  var mouseDown = false
  var mouseDownPos = 0
  var HANDLE_LEFT = 357
  var CONTENT_LEFT = 370
  var SIDEBAR_WIDTH = 360
  handle.on('mousedown', function (e) {
    mouseDown = true
    mouseDownPos = e.pageX
    $(document.body).addClass('resize-mode')
  })

  $(document)
    .on('mousemove', function (e) {
      requestAnimationFrame(function () {
        if (!mouseDown) {
          return
        }
        if (e.pageX < 20) {
          return
        }
        if (e.pageX > window.innerWidth * 0.7) {
          return
        }
        var offset = e.pageX - mouseDownPos
        HANDLE_LEFT += offset
        SIDEBAR_WIDTH += offset
        CONTENT_LEFT += offset

        mouseDownPos = e.pageX

        handle.css('left', `${HANDLE_LEFT + offset}px`)
        sidebar.css('width', `${SIDEBAR_WIDTH + offset}px`)
        content.css('margin-left', `${CONTENT_LEFT + offset}px`)
      })
    })
    .on('mouseup', function () {
      mouseDown = false
      $(document.body).removeClass('resize-mode')
    })
  $('#catalog').on('click', 'div.item-content.is-dir', function name() {
    $(this).parent().toggleClass('collapsed')
  })

  $('#btn-expand-all').click(function () {
    $('#catalog').find('li.catalog-item.collapsed').removeClass('collapsed')
  })
  $('#btn-collapse-all').click(function () {
    $('#catalog').find('li.catalog-item').addClass('collapsed')
  })

  $('#btn-locate-file').click(function () {
    var currentFile = $('div.item-content.active')
    if (!currentFile.length) {
      return
    }
    currentFile.parentsUntil('#catalog').each(function () {
      if (this.tagName !== 'LI') {
        return
      }
      $(this).removeClass('collapsed')
    })
    currentFile.get(0).scrollIntoView()
  })
})
